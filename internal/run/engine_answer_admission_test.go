package run

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/responsecontract"
	productschema "github.com/wikey/chorus-review/schemas"
)

func TestForwardOperatorSchemaReadsExactSelectedBody(t *testing.T) {
	for _, name := range []string{"framing-input-response-v2.schema.json", "framing-text-answers-v1.schema.json", "problem-portfolio-response-v1.schema.json", "problem-options-input-response-v1.schema.json", "option-choice-response-v3.schema.json", "implementation-report-response-v2.schema.json"} {
		t.Run(name, func(t *testing.T) {
			_, reader, _ := choiceRunFixture(t)
			body, err := productschema.Read(name)
			if err != nil {
				t.Fatal(err)
			}
			ref, err := reader.PutBlob(body)
			if err != nil {
				t.Fatal(err)
			}
			actual, err := readOperatorResponseSchema(reader, ref)
			if err != nil || !bytes.Equal(actual, body) {
				t.Fatal("exact selected schema refused", err)
			}
			wrongLength := ref
			wrongLength.ByteLength++
			if _, err = readOperatorResponseSchema(reader, wrongLength); err == nil {
				t.Fatal("wrong direct schema length admitted")
			}
			blob, err := reader.BlobPath(ref)
			if err != nil {
				t.Fatal(err)
			}
			for _, changed := range [][]byte{append(append([]byte{}, body...), '\n'), append([]byte(" "), bytes.TrimSuffix(body, []byte{'\n'})...)} {
				if err := os.WriteFile(blob, changed, 0600); err != nil {
					t.Fatal(err)
				}
				if _, err = readOperatorResponseSchema(reader, ref); err == nil {
					t.Fatal("changed selected schema body admitted")
				}
			}
			if err = os.WriteFile(blob, body, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err = readOperatorResponseSchema(reader, ref); err != nil {
				t.Fatal("restored exact schema refused", err)
			}
		})
	}
}

// These are actual public-ingress prefixes and controlled local custody faults,
// not arbitrary-provider, hostile-writer or natural-crash qualification.
func TestFreshForwardCueCustodyAndPreparedPublication(t *testing.T) {
	root, path, state := questionMCPUntil051(t, "aria", nil, "framing_input")
	reader := mustReader(t, path)
	brief, err := readJSON[framingInputBriefV1](reader, state.PendingInteraction.Brief)
	if err != nil {
		t.Fatal(err)
	}
	answer := writeStructuredCue(t, root, "fresh-custody-stop.yaml", brief.InteractionRef, map[string]any{"response_schema": framingInputResponseV2, "action": "stop"})
	original, err := os.ReadFile(answer)
	if err != nil {
		t.Fatal(err)
	}
	header, err := decodeStrict[cueHeader](original)
	if err != nil {
		t.Fatal(err)
	}
	calls, err := os.ReadFile(filepath.Join(root, "calls"))
	if err != nil {
		t.Fatal(err)
	}
	schemaPath, err := reader.BlobPath(brief.ResponseSchema)
	if err != nil {
		t.Fatal(err)
	}
	schema, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := readJSON[BundleBindingV1](reader, state.Configuration.BundleBinding.Content)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(binding.PhysicalRoot, root+string(filepath.Separator)) {
		t.Fatal("custody fault target is not the private native fixture")
	}
	member := filepath.Join(binding.PhysicalRoot, "share/chorus-review/schemas/framing-input-response-v2.schema.json")
	memberBody, err := os.ReadFile(member)
	if err != nil {
		t.Fatal(err)
	}
	memberInfo, err := os.Stat(member)
	if err != nil {
		t.Fatal(err)
	}
	for _, fault := range []string{"schema-same-length-valid-JSON", "schema-missing", "physical-member-changed", "physical-root-relocated"} {
		t.Run(fault, func(t *testing.T) {
			restore := func() {}
			switch fault {
			case "schema-same-length-valid-JSON":
				changed := append([]byte(" "), bytes.TrimSuffix(schema, []byte{'\n'})...)
				response, _ := json.Marshal(map[string]any{"response_schema": framingInputResponseV2, "action": "stop"})
				if len(changed) != len(schema) {
					t.Fatal("expected a same-length whitespace change")
				}
				if _, err := responsecontract.Validate(changed, response); err != nil {
					t.Fatal("counterexample is not a valid equivalent schema", err)
				}
				if err := os.WriteFile(schemaPath, changed, 0600); err != nil {
					t.Fatal(err)
				}
				restore = func() {
					if err := os.WriteFile(schemaPath, schema, 0600); err != nil {
						t.Fatal(err)
					}
				}
			case "schema-missing":
				if err := os.Remove(schemaPath); err != nil {
					t.Fatal(err)
				}
				restore = func() {
					if err := os.WriteFile(schemaPath, schema, 0600); err != nil {
						t.Fatal(err)
					}
				}
			case "physical-member-changed":
				if err := os.WriteFile(member, append(append([]byte{}, memberBody...), '\n'), memberInfo.Mode().Perm()); err != nil {
					t.Fatal(err)
				}
				restore = func() {
					if err := os.WriteFile(member, memberBody, memberInfo.Mode().Perm()); err != nil {
						t.Fatal(err)
					}
				}
			case "physical-root-relocated":
				if err := os.Rename(binding.PhysicalRoot, binding.PhysicalRoot+".moved"); err != nil {
					t.Fatal(err)
				}
				restore = func() {
					if err := os.Rename(binding.PhysicalRoot+".moved", binding.PhysicalRoot); err != nil {
						t.Fatal(err)
					}
				}
			}
			defer restore()
			before := waveManagedSnapshot(t, path)
			_, refused := (Service{}).Cue(context.Background(), CueInput{RunPath: path, AnswerPath: answer})
			afterCalls, readErr := os.ReadFile(filepath.Join(root, "calls"))
			if refused == nil || readErr != nil || !bytes.Equal(calls, afterCalls) || !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
				t.Fatal("faulting fresh Cue changed managed operands or launched", refused, readErr)
			}
			if strings.HasPrefix(fault, "schema-") && !strings.Contains(refused.Error(), "operator response schema custody:") {
				t.Fatal("schema custody fault collapsed into invalid content", refused)
			}
			if strings.HasPrefix(fault, "physical-") && !strings.Contains(refused.Error(), "bundle_") {
				t.Fatal("physical bundle fault collapsed into invalid content", refused)
			}
		})
	}
	writer, lockedReader, warnings, runDir, err := openRunCustody(path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	before := waveManagedSnapshot(t, path)
	prepared, err := (Service{}).prepareFreshOperatorCue(lockedReader, runDir, header, original)
	if err != nil || prepared == nil || prepared.Answer.Action != "stop" || len(prepared.Answer.PrivateBlobs) != 0 || !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
		_ = writer.Close()
		t.Fatal("private exact-body preparation failed or wrote", err)
	}
	for _, mutation := range []string{"request-sequence", "configuration", "presentation", "revision", "operation"} {
		t.Run(mutation, func(t *testing.T) {
			foreign := *prepared
			switch mutation {
			case "request-sequence":
				foreign.RequestSequence++
			case "configuration":
				foreign.Configuration.ByteLength++
			case "presentation":
				foreign.Presentation.ByteLength++
			case "revision":
				foreign.Revision++
			case "operation":
				foreign.Description.ID = "foreign"
			}
			if _, err := (Service{}).publishPreparedOperatorCue(writer, lockedReader, runDir, warnings, state, foreign); err == nil || !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
				t.Fatal("copied prepared fields authorized publication", err)
			}
		})
	}
	// A second fresh admission refuses a missing brief/schema. The current
	// writer still needs its observed inputs for physical synchronization.
	briefPath, err := lockedReader.BlobPath(state.PendingInteraction.Brief)
	if err != nil {
		t.Fatal(err)
	}
	restore := withholdTestFiles(t, schemaPath, briefPath)
	if _, err = (Service{}).prepareFreshOperatorCue(lockedReader, runDir, header, original); err == nil {
		t.Fatal("fresh admission ignored missing original brief/schema")
	}
	restore()
	if _, _, _, _, _, err = repairLockedRun(writer, lockedReader, warnings, runDir); err != nil {
		t.Fatal(err)
	}
	if _, err = (Service{}).publishPreparedOperatorCue(writer, lockedReader, runDir, warnings, state, *prepared); err != nil {
		t.Fatal("publisher re-admitted the prepared answer", err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	withholdTestFiles(t, schemaPath, briefPath)
	if _, err = (Service{}).Continue(context.Background(), path); err != nil {
		t.Fatal("accepted completion reopened original brief/schema", err)
	}
	finished := readRunState(t, path)
	if finished.Run.Status != "terminal" || finished.PendingInteraction != nil {
		t.Fatal("prepared native Stop did not complete", finished.Run.Status)
	}
	admitted, err := ReadReducedRunLogV2(mustReader(t, path), path)
	if err != nil {
		t.Fatal(err)
	}
	answered := 0
	for _, entry := range admitted.Entries {
		if entry.Kind == "interaction_answered" && entry.StepRef != nil && *entry.StepRef == "framing_input" {
			answered++
		}
	}
	if answered != 1 {
		t.Fatal("fresh accepted answer repeated", answered)
	}
	finalCalls, err := os.ReadFile(filepath.Join(root, "calls"))
	if err != nil || !bytes.Equal(calls, finalCalls) {
		t.Fatal("Stop or custody checks dispatched", err)
	}
}
