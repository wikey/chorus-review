package inference

import (
	"context"
	"fmt"
	"time"
)

const (
	MinClientTimeoutMS   = 1
	MaxClientTimeoutMS   = 3600000
	MinClientTermGraceMS = 0
	MaxClientTermGraceMS = 30000
	MinClientStdoutBytes = 1
	MaxClientStdoutBytes = 16777216
	MinClientStderrBytes = 1
	MaxClientStderrBytes = 4194304
)

type admittedTiming struct {
	timeoutMS, operationMS      int64
	execution, operation, grace time.Duration
}

// timingForAdmittedLimits projects captured values without re-admitting them.
func timingForAdmittedLimits(l Limits) admittedTiming {
	timeoutMS, graceMS := int64(l.TimeoutMS), int64(l.TermGraceMS)
	operationMS := timeoutMS + graceMS
	return admittedTiming{timeoutMS: timeoutMS, operationMS: operationMS,
		execution: time.Duration(timeoutMS) * time.Millisecond,
		operation: time.Duration(operationMS) * time.Millisecond,
		grace:     time.Duration(graceMS) * time.Millisecond}
}

func timingBounds(ctx context.Context, origin time.Time, timing admittedTiming) (time.Time, time.Time) {
	execution, operation := origin.Add(timing.execution), origin.Add(timing.operation)
	if caller, ok := ctx.Deadline(); ok {
		if caller.Before(execution) {
			execution = caller
		}
		if caller.Before(operation) {
			operation = caller
		}
	}
	return execution, operation
}

// ClientLimitPresence identifies numeric fields supplied at catalog admission.
// It is transient and is not captured as execution authority.
type ClientLimitPresence struct {
	Timeout, TermGrace, Stdout, Stderr bool
}

// ClientLimitError contains a decoded integer and fixed policy metadata.
type ClientLimitError struct {
	Field           string
	Value, Min, Max int
	Unit            string
}

func (e *ClientLimitError) Error() string {
	return fmt.Sprintf("%s is %d; supported range is %d–%d %s", e.Field, e.Value, e.Min, e.Max, e.Unit)
}

// AdmitClientLimits checks only supplied decoded values at catalog admission.
func AdmitClientLimits(l Limits, p ClientLimitPresence) error {
	for _, v := range []struct {
		present         bool
		value, min, max int
		field, unit     string
	}{
		{p.Timeout, l.TimeoutMS, MinClientTimeoutMS, MaxClientTimeoutMS, "timeout_ms", "ms"},
		{p.TermGrace, l.TermGraceMS, MinClientTermGraceMS, MaxClientTermGraceMS, "term_grace_ms", "ms"},
		{p.Stdout, l.MaxStdoutBytes, MinClientStdoutBytes, MaxClientStdoutBytes, "max_stdout_bytes", "bytes"},
		{p.Stderr, l.MaxStderrBytes, MinClientStderrBytes, MaxClientStderrBytes, "max_stderr_bytes", "bytes"},
	} {
		if v.present && (v.value < v.min || v.value > v.max) {
			return &ClientLimitError{Field: v.field, Value: v.value, Min: v.min, Max: v.max, Unit: v.unit}
		}
	}
	return nil
}
