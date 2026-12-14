package run

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// Synthetic captured envelopes and a bounded test schema isolate supply preparation.
// These are not canonical product-schema or managed recovery journeys.
func Test051OptionsSupplyCapturedRequest(t *testing.T) {
	type fixture struct {
		reader   *store.Store
		failure  assignmentRecoveryFailure
		action   assignmentRecoveryActionV1
		envelope request.ExecutorRequestV8
		attempt  inferenceAttemptWire
		response []byte
	}
	encode := func(t *testing.T, value any) []byte {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	put := func(t *testing.T, reader *store.Store, value any) store.ContentRef {
		t.Helper()
		ref, err := putJSON(reader, value)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	capture := func(t *testing.T, f *fixture) {
		t.Helper()
		f.attempt.RequestRef = put(t, f.reader, f.envelope)
		f.failure.AttemptRefs = []store.ContentRef{put(t, f.reader, f.attempt)}
	}
	response := func(t *testing.T, f *fixture, data []byte) {
		t.Helper()
		f.response = data
		if err := os.WriteFile(f.action.ResponsePath, data, 0600); err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(data)
		f.action.ResponseSHA256 = hex.EncodeToString(digest[:])
	}
	makeFixture := func(t *testing.T, family string) fixture {
		t.Helper()
		_, reader, _ := choiceRunFixture(t)
		work, _ := choiceWork(t, reader, "problem-1", "guidance-1")
		f := fixture{reader: reader,
			failure: assignmentRecoveryFailure{Assignment: AssignmentV1{StepRef: "options_" + family, RoleID: "selected-member"}, AssignmentContent: mustBlob(t, reader, "selected-owner"), CurrentTarget: "selected-target"},
			action:  assignmentRecoveryActionV1{Action: "operator_supply_response", Preparation: "manual", ResponsePath: filepath.Join(t.TempDir(), "response.json")},
		}
		f.envelope = request.ExecutorRequestV8{SchemaVersion: 8, RequestSchema: "synthetic-admitted-request", RoleID: "recorded-role-marker", AssignmentRef: mustBlob(t, reader, "recorded-request-owner-marker"), ResponseContract: request.ResponseContract{ArtifactType: "captured-response", SHA256: "captured-digest-marker"}}
		f.envelope.Target.TargetRef = "recorded-request-target-marker"
		var task any
		var supplied any
		if family == "generate" {
			task = request.OptionsGenerationInputV8{UnitRef: "problem-1", Content: work, MaximumCandidates: 2, SourceLocations: []request.OptionsSourceLocationV8{{Alias: "source-1"}}}
			f.envelope.ResponseContract.ModelCallBinding = &request.ModelCallContextBinding{ContextRef: catalog.ContextOptionCandidatesFramedGeneralV2}
			f.envelope.ResponseContract.CanonicalSchema = []byte(`{"type":"object","required":["candidates"],"properties":{"candidates":{"type":"array"}},"additionalProperties":false}`)
			supplied = optionsCandidatesResponseV8{Candidates: []optionsCandidateV8{collectorCompleteCandidate051()}}
		} else {
			task = request.OptionsEvaluationInputV8{UnitRef: "problem-1", Content: work, PeerCandidates: []request.OptionsEvaluationPeerV8{{CandidateRef: "peer-1"}}, Criteria: []string{"criterion"}}
			f.envelope.ResponseContract.CanonicalSchema = []byte(`{"type":"object","required":["evaluations"],"properties":{"evaluations":{"type":"array"}},"additionalProperties":false}`)
			var value optionsEvaluationsResponseV8
			if err := json.Unmarshal([]byte(`{"evaluations":[{"candidate_ref":"peer-1","classifications":{"criterion":"yes"},"rationale":"Captured rubric met"}]}`), &value); err != nil {
				t.Fatal(err)
			}
			supplied = value
		}
		f.envelope.RequestSuffixParts = []request.PartV2{{}, {Content: encode(t, task)}}
		f.attempt = inferenceAttemptWire{AssignmentRef: mustBlob(t, reader, "recorded-attempt-owner-marker"), TargetRef: "recorded-attempt-target-marker", StageRef: "recorded-stage-marker"}
		capture(t, &f)
		response(t, &f, append(append([]byte(" \n"), encode(t, supplied)...), '\n'))
		return f
	}
	accept := func(t *testing.T, f fixture) {
		t.Helper()
		value, err := prepareOptionsSupplyV8(f.reader, f.failure, f.action)
		if err != nil || value.Rejected || value.Parsed == nil {
			t.Fatalf("captured supply: rejected=%v, err=%v", value.Rejected, err)
		}
		if !bytes.Equal(value.Exact, f.response) || value.RequestRef != f.attempt.RequestRef || !reflect.DeepEqual(value.Contract, f.envelope.ResponseContract) || !bytes.Equal(value.Structured, encode(t, value.Parsed)) {
			t.Fatal("exact response, captured request/contract or structured result changed")
		}
	}
	for _, family := range []string{"generate", "evaluate"} {
		t.Run(family+" captured request", func(t *testing.T) {
			f := makeFixture(t, family)
			if _, err := request.DecodeExecutorRequestV8(encode(t, f.envelope)); err == nil {
				t.Fatal("synthetic envelope unexpectedly qualifies as fresh")
			}
			accept(t, f)
		})
		t.Run(family+" recorded first attempt", func(t *testing.T) {
			f := makeFixture(t, family)
			f.failure.AttemptRefs = append(f.failure.AttemptRefs, mustBlob(t, f.reader, "unused later attempt marker"))
			accept(t, f)
		})
		for _, test := range []struct {
			name   string
			mutate func(*fixture)
		}{
			{"no attempt", func(f *fixture) { f.failure.AttemptRefs = nil }},
			{"unreadable attempt", func(f *fixture) { f.failure.AttemptRefs[0] = store.ContentRef{} }},
			{"undecodable attempt", func(f *fixture) { f.failure.AttemptRefs[0] = mustBlob(t, f.reader, "{") }},
			{"unreadable request", func(f *fixture) {
				f.attempt.RequestRef = store.ContentRef{}
				f.failure.AttemptRefs[0] = put(t, f.reader, f.attempt)
			}},
			{"undecodable request", func(f *fixture) {
				f.attempt.RequestRef = mustBlob(t, f.reader, "{")
				f.failure.AttemptRefs[0] = put(t, f.reader, f.attempt)
			}},
			{"missing task", func(f *fixture) { f.envelope.RequestSuffixParts = nil; capture(t, f) }},
			{"undecodable task", func(f *fixture) { f.envelope.RequestSuffixParts[1].Content = []byte("{"); capture(t, f) }},
			{"missing schema", func(f *fixture) { f.envelope.ResponseContract.CanonicalSchema = nil; capture(t, f) }},
		} {
			t.Run(family+" "+test.name, func(t *testing.T) {
				f := makeFixture(t, family)
				test.mutate(&f)
				if _, err := prepareOptionsSupplyV8(f.reader, f.failure, f.action); err == nil {
					t.Fatal("missing or unreadable required captured data accepted")
				}
			})
		}
		for _, malformed := range []string{"{", `[]`, `{"candidates":"wrong","evaluations":"wrong"}`} {
			t.Run(family+" fresh shape "+malformed, func(t *testing.T) {
				f := makeFixture(t, family)
				response(t, &f, []byte(malformed))
				value, err := prepareOptionsSupplyV8(f.reader, f.failure, f.action)
				if err != nil || !value.Rejected || value.Parsed != nil || len(value.Structured) != 0 || !bytes.Equal(value.Exact, f.response) {
					t.Fatalf("fresh response refusal: %+v, %v", value, err)
				}
			})
		}
	}
	for _, test := range []struct {
		name   string
		mutate func(*optionsCandidateV8)
	}{
		{"incomplete solution", func(v *optionsCandidateV8) { v.VerificationExpectations = nil }},
		{"foreign source", func(v *optionsCandidateV8) { v.SourceRefs = []string{"foreign"} }},
	} {
		t.Run("fresh generation "+test.name, func(t *testing.T) {
			f := makeFixture(t, "generate")
			candidate := collectorCompleteCandidate051()
			test.mutate(&candidate)
			response(t, &f, encode(t, optionsCandidatesResponseV8{Candidates: []optionsCandidateV8{candidate}}))
			value, err := prepareOptionsSupplyV8(f.reader, f.failure, f.action)
			if err != nil || !value.Rejected {
				t.Fatalf("fresh semantic refusal: rejected=%v, err=%v", value.Rejected, err)
			}
		})
	}
	t.Run("assigned pair accepted and foreign pair refused", func(t *testing.T) {
		f := makeFixture(t, "generate")
		var input request.OptionsGenerationInputV8
		if err := json.Unmarshal(f.envelope.RequestSuffixParts[1].Content, &input); err != nil {
			t.Fatal(err)
		}
		input.AssignedTilt = &deliberate.ProblemDirectionRef{ProblemRef: "problem-1", GuidanceRef: "guidance-1"}
		f.envelope.RequestSuffixParts[1].Content = encode(t, input)
		f.envelope.ResponseContract.ModelCallBinding.ContextRef = catalog.ContextOptionCandidatesFramedAssignedV2
		capture(t, &f)
		directed := collectorCompleteCandidate051()
		directed.Emphasis = optionsCandidateEmphasisV8{stringPtr("problem-1"), stringPtr("guidance-1")}
		response(t, &f, encode(t, optionsCandidatesResponseV8{Candidates: []optionsCandidateV8{directed, collectorCompleteCandidate051()}}))
		accept(t, f)
		directed.Emphasis.GuidanceRef = stringPtr("foreign")
		response(t, &f, encode(t, optionsCandidatesResponseV8{Candidates: []optionsCandidateV8{directed, collectorCompleteCandidate051()}}))
		value, err := prepareOptionsSupplyV8(f.reader, f.failure, f.action)
		if err != nil || !value.Rejected {
			t.Fatalf("foreign pair: rejected=%v, err=%v", value.Rejected, err)
		}
	})
	for _, malformed := range []string{
		`{"evaluations":[{"candidate_ref":"foreign","classifications":{"criterion":"yes"},"rationale":"why"}]}`,
		`{"evaluations":[{"candidate_ref":"peer-1","classifications":{"criterion":"invalid"},"rationale":"why"}]}`,
		`{"evaluations":[{"candidate_ref":"peer-1","classifications":{"criterion":"yes"},"rationale":""}]}`,
	} {
		t.Run("fresh evaluation semantic "+malformed, func(t *testing.T) {
			f := makeFixture(t, "evaluate")
			response(t, &f, []byte(malformed))
			value, err := prepareOptionsSupplyV8(f.reader, f.failure, f.action)
			if err != nil || !value.Rejected {
				t.Fatalf("fresh evaluation refusal: rejected=%v, err=%v", value.Rejected, err)
			}
		})
	}
	for _, test := range []struct {
		name   string
		mutate func(*fixture)
	}{
		{"missing context", func(f *fixture) { f.envelope.ResponseContract.ModelCallBinding = nil; capture(t, f) }},
		{"empty context", func(f *fixture) { f.envelope.ResponseContract.ModelCallBinding.ContextRef = ""; capture(t, f) }},
		{"unknown stage", func(f *fixture) { f.failure.Assignment.StepRef = "other" }},
		{"invalid digest", func(f *fixture) { f.action.ResponseSHA256 = "bad" }},
		{"invalid preparation", func(f *fixture) { f.action.Preparation = "unknown" }},
		{"target remap", func(f *fixture) { f.action.TargetRef = "other" }},
		{"relative response path", func(f *fixture) { f.action.ResponsePath = "response.json" }},
		{"unreadable response", func(f *fixture) { f.action.ResponsePath += ".absent" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := makeFixture(t, "generate")
			test.mutate(&f)
			if _, err := prepareOptionsSupplyV8(f.reader, f.failure, f.action); err == nil {
				t.Fatal("missing data or invalid fresh action accepted")
			}
		})
	}
}
