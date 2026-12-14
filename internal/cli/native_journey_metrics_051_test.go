package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

type nativeResponseMetric051 struct {
	Attempt store.ContentRef `json:"attempt"`
	Content store.ContentRef `json:"content"`
	Bytes   int              `json:"bytes"`
	SHA256  string           `json:"sha256"`
}

type nativeStepMetric051 struct {
	Step          string                    `json:"step"`
	Stage         string                    `json:"stage"`
	Status        string                    `json:"status"`
	Calls         int                       `json:"call_authorizations"`
	Executions    int                       `json:"in_process_fixture_executions"`
	ResponseBytes int                       `json:"response_bytes"`
	Responses     []nativeResponseMetric051 `json:"responses"`
	Started       string                    `json:"logged_start,omitempty"`
	Finished      string                    `json:"logged_finish,omitempty"`
	Elapsed       *float64                  `json:"logged_elapsed_seconds"`
}

// These measurements describe the finite installed journey. Log wall spans include
// scripted interaction/orchestration time and use producer-sampled timestamps;
// they are neither model compute time nor evidence of live speed or tractability.
func recordNativeJourneyMetrics051(t *testing.T, path string, state run.State, profile, focus string) {
	t.Helper()
	reader, _, err := store.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	read := func(ref store.ContentRef) []byte {
		t.Helper()
		body, err := reader.ReadBlob(ref)
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	digest := func(body []byte) string {
		h := sha256.Sum256(body)
		return hex.EncodeToString(h[:])
	}
	steps := make([]*nativeStepMetric051, 0, len(state.Steps))
	byStep := map[string]*nativeStepMetric051{}
	var briefRef store.ContentRef
	for _, step := range state.Steps {
		m := &nativeStepMetric051{Step: step.StepRef, Stage: step.StageRef, Status: step.Status, Responses: []nativeResponseMetric051{}}
		steps = append(steps, m)
		byStep[step.StepRef] = m
		for _, artifact := range step.Attempts {
			switch artifact.ArtifactType {
			case run.InferenceProcessArtifactV2:
				var process struct {
					Evidence inference.AttemptEvidenceV2 `json:"evidence"`
				}
				if err := json.Unmarshal(read(artifact.Content), &process); err != nil {
					t.Fatal(err)
				}
				if process.Evidence.Identity.Kind != inference.FixtureProcessKindV2 || process.Evidence.Outcome != inference.OutcomeAccepted {
					t.Fatalf("metrics expected an accepted in-process fixture: %+v", process.Evidence)
				}
				m.Executions++
			case run.ReviewAttemptArtifactV3, "chorus-review.inference-attempt.v2":
				var attempt struct {
					Content *store.ContentRef `json:"provider_content_ref"`
				}
				if err := json.Unmarshal(read(artifact.Content), &attempt); err != nil {
					t.Fatal(err)
				}
				if attempt.Content == nil {
					t.Fatalf("metrics missing response for %s", artifact.Content.BlobRef)
				}
				body := read(*attempt.Content)
				m.ResponseBytes += len(body)
				m.Responses = append(m.Responses, nativeResponseMetric051{Attempt: artifact.Content, Content: *attempt.Content, Bytes: len(body), SHA256: digest(body)})
			}
		}
		for _, output := range step.Outputs {
			if output.ArtifactType == "chorus-review.implementation-brief.v4" {
				if briefRef.BlobRef != "" {
					t.Fatal("metrics found multiple published Briefs")
				}
				briefRef = output.Content
			}
		}
	}
	log, err := reader.ReadRunLogV2(path)
	if err != nil || log.FirstUnreadable != nil || len(log.Entries) == 0 {
		t.Fatalf("metrics log: %v / %+v", err, log.FirstUnreadable)
	}
	parse := func(value string) time.Time {
		t.Helper()
		at, err := time.Parse(time.RFC3339Nano, value)
		if err != nil {
			t.Fatal(err)
		}
		return at
	}
	for _, entry := range log.Entries {
		if entry.StepRef == nil {
			continue
		}
		m := byStep[*entry.StepRef]
		if m == nil {
			t.Fatalf("metrics log step absent: %s", *entry.StepRef)
		}
		switch entry.Kind {
		case "call_authorized":
			m.Calls++
		case "stage_started":
			if m.Started != "" {
				t.Fatalf("metrics repeated start: %s", m.Step)
			}
			m.Started = entry.ObservedAt
		case "stage_finished":
			if m.Finished != "" {
				t.Fatalf("metrics repeated finish: %s", m.Step)
			}
			m.Finished = entry.ObservedAt
		}
	}
	calls, executions, volume := 0, 0, 0
	for _, m := range steps {
		if m.Calls != m.Executions || m.Calls != len(m.Responses) {
			t.Fatalf("metrics call/execution/response mismatch: %+v", m)
		}
		calls += m.Calls
		executions += m.Executions
		volume += m.ResponseBytes
		if m.Started != "" && m.Finished != "" {
			elapsed := parse(m.Finished).Sub(parse(m.Started)).Seconds()
			if elapsed < 0 {
				t.Fatalf("metrics clock reversed: %+v", m)
			}
			m.Elapsed = &elapsed
		}
	}
	if state.Run.Status != "terminal" || briefRef.BlobRef == "" || calls == 0 || volume == 0 {
		t.Fatal("metrics require completed journey, Brief and responses")
	}
	brief := read(briefRef)
	payload := map[string]any{
		"profile": profile, "focus": focus, "status": state.Run.Status,
		"scope":               "offline in-process fixture; no live quality, tractability or speedup claim",
		"call_authorizations": calls, "in_process_fixture_executions": executions,
		"live_provider_calls": 0, "external_inference_processes": 0,
		"response_bytes_per_call_total": volume, "steps": steps,
		"logged_run_elapsed_seconds": parse(log.Entries[len(log.Entries)-1].ObservedAt).Sub(parse(log.Entries[0].ObservedAt)).Seconds(),
		"time_basis":                 "producer-sampled stage_started to stage_finished wall timestamps, including scripted interaction/orchestration; null when boundary absent; not model compute time",
		"volume_basis":               "actual provider_content_ref bytes summed per attempt, including repeated identical content; excludes request, protocol and operator-answer bytes",
		"brief_ref":                  briefRef, "brief_bytes": len(brief), "brief_sha256": digest(brief),
	}
	wire, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("SC003_METRICS %s", wire)
	t.Logf("SC003_BRIEF %s", brief)
}
