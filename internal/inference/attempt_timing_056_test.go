package inference

import (
	"context"
	"reflect"
	"syscall"
	"testing"
	"time"
)

func Test056AdmittedTiming(t *testing.T) {
	for _, tc := range []struct {
		limits                      Limits
		timeoutMS, operationMS      int64
		execution, operation, grace time.Duration
	}{
		{Limits{TimeoutMS: 1, TermGraceMS: 0}, 1, 1, time.Millisecond, time.Millisecond, 0},
		{Limits{TimeoutMS: 3600001, TermGraceMS: 0}, 3600001, 3600001, 3600001000000, 3600001000000, 0},
		{Limits{TimeoutMS: 100, TermGraceMS: 30001}, 100, 30101, 100000000, 30101000000, 30001000000},
		{Limits{TimeoutMS: 3600000, TermGraceMS: 30000}, 3600000, 3630000, 3600000000000, 3630000000000, 30000000000},
	} {
		got := timingForAdmittedLimits(tc.limits)
		if got.timeoutMS != tc.timeoutMS || got.operationMS != tc.operationMS || got.execution != tc.execution || got.operation != tc.operation || got.grace != tc.grace {
			t.Fatalf("projection: %+v", got)
		}
	}
	origin := time.Unix(1000, 0)
	timing := timingForAdmittedLimits(Limits{TimeoutMS: 100, TermGraceMS: 50})
	for _, tc := range []struct {
		name                         string
		caller                       time.Duration
		useCaller                    bool
		wantExecution, wantOperation time.Duration
	}{
		{"absent", 0, false, 100 * time.Millisecond, 150 * time.Millisecond},
		{"earlier", 50 * time.Millisecond, true, 50 * time.Millisecond, 50 * time.Millisecond},
		{"between", 125 * time.Millisecond, true, 100 * time.Millisecond, 125 * time.Millisecond},
		{"later", 200 * time.Millisecond, true, 100 * time.Millisecond, 150 * time.Millisecond},
		{"expired", -time.Millisecond, true, -time.Millisecond, -time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			if tc.useCaller {
				var cancel context.CancelFunc
				ctx, cancel = context.WithDeadline(ctx, origin.Add(tc.caller))
				defer cancel()
			}
			execution, operation := timingBounds(ctx, origin, timing)
			if execution.Sub(origin) != tc.wantExecution || operation.Sub(origin) != tc.wantOperation {
				t.Fatalf("bounds=%v,%v", execution.Sub(origin), operation.Sub(origin))
			}
		})
	}
}

// Exercise the retained launch path itself: a late controller observation
// must pass the original operation bound, not a fresh grace interval.
func Test056AdmittedTimingRetainedLaunch(t *testing.T) {
	requireLinuxLauncherTest(t, "TestDarwinCatalogGeneratedMCPLifetime057 and TestDarwinOwnedExecutionDeadline057")
	origin := time.Now()
	ops := defaultLaunchProcessOps()
	clockCalls := 0
	ops.now = func() time.Time {
		clockCalls++
		if clockCalls <= 2 {
			return origin
		}
		return origin.Add(1499500 * time.Microsecond)
	}
	var waited time.Duration
	ops.sleep = func(d time.Duration) { waited = d }
	signal := ops.signal
	var signals []syscall.Signal
	ops.signal = func(pid int, sig syscall.Signal) error { signals = append(signals, sig); return signal(pid, sig) }
	result := launchClientModeWithOps(context.Background(), []string{"/bin/sh", "-c", "exec sleep 5"}, nil, t.TempDir(), Limits{TimeoutMS: 1000, TermGraceMS: 500, MaxStdoutBytes: 1024, MaxStderrBytes: 1024}, nil, ops)
	if !result.Started || !result.TimeLimitExceeded || !reflect.DeepEqual(signals, []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL}) || waited != 500*time.Microsecond {
		t.Fatalf("retained launch: result=%+v signals=%v wait=%v", result, signals, waited)
	}
}

func Test056ZeroGraceEscalation(t *testing.T) {
	origin := time.Unix(1000, 0)
	for _, tc := range []struct {
		name                                  string
		grace, operation, afterTERM, wantWait time.Duration
	}{
		{"zero", 0, 0, 0, 0},
		{"zero-early-cancel", 0, 100 * time.Millisecond, 0, 0},
		{"expired", 10 * time.Millisecond, 10 * time.Millisecond, 11 * time.Millisecond, 0},
		{"exact", 10 * time.Millisecond, 10 * time.Millisecond, 10 * time.Millisecond, 0},
		{"late-submillisecond", 10 * time.Millisecond, 10 * time.Millisecond, 9500 * time.Microsecond, 500 * time.Microsecond},
		{"early-cancel", 10 * time.Millisecond, 100 * time.Millisecond, 0, 10 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := origin
			var events []string
			var waited time.Duration
			ops := launchProcessOps{
				signal: func(pid int, signal syscall.Signal) error {
					if pid != 42 {
						t.Fatalf("pid=%d", pid)
					}
					if signal == syscall.SIGTERM {
						events = append(events, "TERM")
						now = origin.Add(tc.afterTERM)
					} else if signal == syscall.SIGKILL {
						events = append(events, "KILL")
					} else {
						t.Fatalf("signal=%v", signal)
					}
					return nil
				},
				now:   func() time.Time { events = append(events, "NOW"); return now },
				sleep: func(d time.Duration) { events = append(events, "WAIT"); waited = d },
			}
			terminateGroup(42, tc.grace, origin.Add(tc.operation), ops)
			want := []string{"TERM", "NOW", "KILL"}
			if tc.wantWait > 0 {
				want = []string{"TERM", "NOW", "WAIT", "KILL"}
			}
			if !reflect.DeepEqual(events, want) || waited != tc.wantWait {
				t.Fatalf("events=%v wait=%v", events, waited)
			}
		})
	}
}
