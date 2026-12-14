package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
	"go.yaml.in/yaml/v3"
)

// Genuine current public capture; mutations below are private construction
// operands, not a product rewrite or public continuation qualification.
func TestCapturedV8ProfilePolicyNativeRestorationAndDirectFaults(t *testing.T) {
	_, path, state := questionMCPUntil051(t, "contrasto", func(root string) { configureCurrentCapturedCapacities(t, root, 3, 4, 9) }, "review")
	reader := mustReader(t, path)
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	prepared, _, err := restorePreparedV8(reader, state, *reviewStep(&state))
	if err != nil || prepared.Profile.Framing == nil || prepared.Profile.OptionsChorus == nil {
		t.Fatal("genuine required current policy", err)
	}
	if got := []int{prepared.Profile.ReviewChorus.MaxParallelCalls, prepared.Profile.Framing.MaxParallelCalls, prepared.Profile.OptionsChorus.MaxParallelCalls}; !reflect.DeepEqual(got, []int{3, 4, 9}) {
		t.Fatal(got)
	}
	profileWire, err := reader.ReadBlob(resolution.EffectiveProfile.ResolvedProfileRef)
	if err != nil {
		t.Fatal(err)
	}
	for _, defect := range []string{"version-1", "version-2", "review_chorus-missing", "framing_chorus-missing", "options_chorus-missing", "review_chorus-null", "framing_chorus-negative", "options_chorus-float"} {
		t.Run(defect, func(t *testing.T) {
			changed := resolution
			if strings.HasPrefix(defect, "version-") {
				// The historical per-profile version has no current counterpart.
				// This explicitly probes the selected catalog identity axis.
				wire, err := reader.ReadBlob(resolution.EffectiveProfile.ProfileCatalogRef)
				if err != nil {
					t.Fatal(err)
				}
				var value map[string]any
				if err := yaml.Unmarshal(wire, &value); err != nil {
					t.Fatal(err)
				}
				version := 1
				if defect == "version-2" {
					version = 2
				}
				value["catalog_version"] = version
				wire, err = yaml.Marshal(value)
				if err != nil {
					t.Fatal(err)
				}
				if err := validateCapturedProfileCatalogIdentityV4(wire); err == nil {
					t.Fatal("foreign captured catalog identity accepted")
				}
				ref, err := reader.PutBlob(wire)
				if err != nil {
					t.Fatal(err)
				}
				changed.EffectiveProfile.ProfileCatalogRef = ref
				changed.Origins = append([]catalog.ConfigurationOriginV1(nil), resolution.Origins...)
				found := false
				for i := range changed.Origins {
					if changed.Origins[i].InputKind == catalog.ConfigurationInputProfileCatalog {
						changed.Origins[i].ContentRef = ref
						found = true
					}
				}
				if !found {
					t.Fatal("actual captured profile catalog origin absent")
				}
			} else {
				var value map[string]any
				if err := json.Unmarshal(profileWire, &value); err != nil {
					t.Fatal(err)
				}
				parts := strings.Split(defect, "-")
				stage := parts[0]
				if stage == "framing_chorus" {
					stage = "framing"
				}
				block := value[stage].(map[string]any)
				switch parts[1] {
				case "missing":
					delete(block, "max_parallel_calls")
				case "null":
					block["max_parallel_calls"] = nil
				case "negative":
					block["max_parallel_calls"] = -1
				case "float":
					block["max_parallel_calls"] = 1.5
				}
				wire, err := json.Marshal(value)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := decodeCapturedV8ProfilePolicy(wire, resolution.EffectiveProfile); err == nil {
					t.Fatal("invalid required current policy accepted")
				}
				changed.EffectiveProfile.ResolvedProfileRef, err = reader.PutBlob(wire)
				if err != nil {
					t.Fatal(err)
				}
			}
			bad := state
			bad.Configuration.Resolution.Content, err = putJSON(reader, changed)
			if err != nil {
				t.Fatal(err)
			}
			snapshot := waveManagedSnapshot(t, path)
			if _, _, err := restorePreparedV8(reader, bad, *reviewStep(&bad)); err == nil {
				t.Fatal("direct current construction accepted defective captured policy")
			}
			if !reflect.DeepEqual(snapshot, waveManagedSnapshot(t, path)) {
				t.Fatal("private required policy refusal mutated managed operands")
			}
		})
	}
}

func TestCapturedV8ProfilePolicyZeroAbsenceAndDecoderFaults(t *testing.T) {
	zero := 0
	for _, tc := range []struct {
		name, wire       string
		framing, options *int
		valid            bool
	}{
		{"disabled", `{"profile_id":"x","review_chorus":{"max_parallel_calls":0}}`, nil, nil, true},
		{"enabled-zero", `{"profile_id":"x","review_chorus":{"max_parallel_calls":0},"framing":{"max_parallel_calls":0},"options_chorus":{"max_parallel_calls":0}}`, &zero, &zero, true},
		{"missing-zero", `{"profile_id":"x","review_chorus":{}}`, nil, nil, false},
		{"null-zero", `{"profile_id":"x","review_chorus":{"max_parallel_calls":null}}`, nil, nil, false},
		{"missing-enabled", `{"profile_id":"x","review_chorus":{"max_parallel_calls":0}}`, &zero, nil, false},
		{"null-disabled", `{"profile_id":"x","review_chorus":{"max_parallel_calls":0},"framing":null}`, nil, nil, false},
		{"unexpected-enabled", `{"profile_id":"x","review_chorus":{"max_parallel_calls":0},"options_chorus":{"max_parallel_calls":0}}`, nil, nil, false},
		{"effective-disagreement", `{"profile_id":"x","review_chorus":{"max_parallel_calls":1}}`, nil, nil, false},
		{"duplicate", `{"profile_id":"x","review_chorus":{"max_parallel_calls":0,"max_parallel_calls":0}}`, nil, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			effective := EffectiveProfileV8{ProfileID: "x", ReviewMaxParallelCalls: 0, FramingMaxParallelCalls: tc.framing, OptionsMaxParallelCalls: tc.options}
			_, err := decodeCapturedV8ProfilePolicy([]byte(tc.wire), effective)
			if (err == nil) != tc.valid {
				t.Fatal("presence/effective capacity verdict", err)
			}
		})
	}
	_, err := decodeCapturedV8ProfilePolicy([]byte("{"), EffectiveProfileV8{ProfileID: "x"})
	var syntax *json.SyntaxError
	if !errors.As(err, &syntax) {
		t.Fatal("native syntax fault replaced", err)
	}
	_, err = decodeCapturedV8ProfilePolicy([]byte(`{"profile_id":"x","review_chorus":{"max_parallel_calls":1.5}}`), EffectiveProfileV8{ProfileID: "x"})
	var typed *json.UnmarshalTypeError
	if !errors.As(err, &typed) {
		t.Fatal("native type fault replaced", err)
	}
}

func capturedPolicyNamedFault(err error, defect string) bool {
	if err == nil {
		return false
	}
	if strings.HasPrefix(defect, "version-") {
		return strings.Contains(err.Error(), "unsupported captured profile catalog identity")
	}
	if strings.HasSuffix(defect, "-float") {
		var typed *json.UnmarshalTypeError
		return errors.As(err, &typed)
	}
	stage := strings.Split(defect, "-")[0]
	if stage == "framing_chorus" {
		stage = "framing"
	}
	return strings.Contains(err.Error(), "captured v8 profile "+stage)
}

func configureCapturedPolicyFallback(t *testing.T, root string) {
	t.Helper()
	configureCurrentCapturedCapacities(t, root, 1, 4, 9)
	profiles := filepath.Join(runFixtureConfigRoot(filepath.Join(root, "config-home")), "profiles.yaml")
	wire, err := os.ReadFile(profiles)
	if err != nil {
		t.Fatal(err)
	}
	var profileCatalog map[string]any
	if err := yaml.Unmarshal(wire, &profileCatalog); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range profileCatalog["profiles"].([]any) {
		profile := item.(map[string]any)
		if profile["profile_id"] != "contrasto" {
			continue
		}
		for _, item := range profile["review_chorus"].(map[string]any)["roles"].([]any) {
			role := item.(map[string]any)
			if role["role_id"] == "systems_architect" {
				role["ordered_inference_targets"] = []string{"systems-architect-primary", "qa-contracts-primary"}
				found = true
			}
		}
	}
	if !found {
		t.Fatal("native fallback role absent")
	}
	wire, err = yaml.Marshal(profileCatalog)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(profiles, wire, 0600); err != nil {
		t.Fatal(err)
	}
	targets := filepath.Join(runFixtureConfigRoot(filepath.Join(root, "config-home")), "target-catalog.yaml")
	wire, err = os.ReadFile(targets)
	if err != nil {
		t.Fatal(err)
	}
	var registry map[string]any
	if err := yaml.Unmarshal(wire, &registry); err != nil {
		t.Fatal(err)
	}
	copyWire, err := json.Marshal(registry["clients"].([]any)[0])
	if err != nil {
		t.Fatal(err)
	}
	var unavailable map[string]any
	if err := json.Unmarshal(copyWire, &unavailable); err != nil {
		t.Fatal(err)
	}
	unavailable["client_ref"] = "unavailable-native-primary"
	unavailable["client_executable_path"] = filepath.Join(root, "explicitly-missing-primary")
	registry["clients"] = append(registry["clients"].([]any), unavailable)
	found = false
	for _, item := range registry["aliases"].([]any) {
		alias := item.(map[string]any)
		if alias["alias"] == "systems-architect-primary" {
			alias["realization"].(map[string]any)["client_ref"] = "unavailable-native-primary"
			found = true
		}
	}
	if !found {
		t.Fatal("native primary alias absent")
	}
	wire, err = yaml.Marshal(registry)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(targets, wire, 0600); err != nil {
		t.Fatal(err)
	}
}

func capturedPolicyPublicFixture(t *testing.T, command string) (string, string, State) {
	t.Helper()
	if command == "cue" {
		root, path, _ := questionMCPUntil051(t, "contrasto", func(root string) { configureCurrentCapturedCapacities(t, root, 3, 4, 9) }, "framing_input")
		// The Review completed factually during sing, so the fresh public
		// adjustment control cuts the log back to the retained decision
		// surface instead of using the retired approval pending.
		cutReviewCompletionLog(t, path, "artifact_published", "review", "chorus-review.normalized-findings.v1")
		walkRetainedReviewSurface(t, path)
		return root, path, readRunState(t, path)
	}
	root, input := questionMCPInput051(t, "contrasto", func(root string) { configureCapturedPolicyFallback(t, root) })
	prior := transitionFault
	transitionFault = func(phase string) error {
		if phase == "successor-persist" {
			return fmt.Errorf("captured-policy-before-fresh-fallback")
		}
		return nil
	}
	t.Cleanup(func() { transitionFault = prior })
	first, err := (Service{}).Sing(context.Background(), input)
	transitionFault = prior
	if err == nil || !strings.Contains(err.Error(), "captured-policy-before-fresh-fallback") {
		t.Fatal("native continuation did not reach fresh fallback cut", err)
	}
	path := ""
	if first.Run != nil {
		path = *first.Run
	} else {
		entries, err := os.ReadDir(filepath.Join(root, "storage"))
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") {
				if path != "" {
					t.Fatal("native cut has multiple owned runs")
				}
				path = filepath.Join(root, "storage", entry.Name())
			}
		}
	}
	if path == "" {
		t.Fatal("native fallback cut has no owned run")
	}
	state := readRunState(t, path)
	if state.PendingInteraction != nil || state.ReviewControl.CurrentCandidateRef != nil || len(state.AssignmentExecution.Assignments) != 6 {
		t.Fatal("native fallback cut crossed its intended construction boundary")
	}
	return root, path, state
}

func exerciseCapturedPolicyPublicCommand(t *testing.T, root, path string, state State, command string) (SingResult, error) {
	t.Helper()
	if command == "continue" {
		return (Service{}).Continue(context.Background(), path)
	}
	if state.PendingInteraction == nil {
		t.Fatal("fresh native adjustment has no current request")
	}
	brief, err := readJSON[reviewControlBriefWire](mustReader(t, path), state.PendingInteraction.Brief)
	if err != nil || len(brief.Facts.RoleFacts) == 0 || len(brief.Facts.RoleFacts[0].CompatibleTargetRefs) == 0 {
		t.Fatalf("retained surface lacks adjustable role facts: %+v %v", brief, err)
	}
	fact := brief.Facts.RoleFacts[0]
	answer := writeStructuredCue(t, root, "fresh-current-policy.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": ReviewControlResponseV2, "action": "adjust_roles", "role_actions": []any{map[string]any{"role_id": fact.RoleID, "action": "dispatch_target", "target_ref": fact.CompatibleTargetRefs[0]}}})
	return (Service{}).Cue(context.Background(), CueInput{RunPath: path, AnswerPath: answer})
}

// This is a test-owned managed-body corruption probe, NOT a digest-valid log
// rewrite or a hostile-writer containment claim. Selected members have genuine
// new refs; the locally trusted configuration object's fixed-size bytes are
// deliberately faulted under its original ref to avoid unrelated owner/ref
// mismatches masking the required body check. The test demands its named fault.
func installCapturedPolicyManagedFault(t *testing.T, reader *store.Store, state State, defect string) {
	t.Helper()
	original, err := reader.ReadBlob(state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	var resolution ConfigurationResolutionV8
	if err := json.Unmarshal(original, &resolution); err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(defect, "version-") {
		wire, err := reader.ReadBlob(resolution.EffectiveProfile.ProfileCatalogRef)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Count(wire, []byte("catalog_version: 4")) != 1 {
			t.Fatal("actual selected catalog identity not uniquely located")
		}
		version := "1"
		if defect == "version-2" {
			version = "2"
		}
		wire = bytes.Replace(wire, []byte("catalog_version: 4"), []byte("catalog_version: "+version), 1)
		path, err := reader.BlobPath(resolution.EffectiveProfile.ProfileCatalogRef)
		if err != nil {
			t.Fatal(err)
		}
		replaceCapturedPolicyManagedBody(t, path, wire)
		return
	} else {
		wire, err := reader.ReadBlob(resolution.EffectiveProfile.ResolvedProfileRef)
		if err != nil {
			t.Fatal(err)
		}
		var profile map[string]any
		if err := json.Unmarshal(wire, &profile); err != nil {
			t.Fatal(err)
		}
		parts := strings.Split(defect, "-")
		stage := parts[0]
		if stage == "framing_chorus" {
			stage = "framing"
		}
		block := profile[stage].(map[string]any)
		switch parts[1] {
		case "missing":
			delete(block, "max_parallel_calls")
		case "null":
			block["max_parallel_calls"] = nil
		case "negative":
			block["max_parallel_calls"] = -1
		case "float":
			block["max_parallel_calls"] = 1.5
		}
		wire, err = json.Marshal(profile)
		if err != nil {
			t.Fatal(err)
		}
		resolution.EffectiveProfile.ResolvedProfileRef = putCapturedPolicyManagedFaultBlob(t, reader, wire)
	}
	fault, err := json.Marshal(resolution)
	if err != nil {
		t.Fatal(err)
	}
	if len(fault) != len(original) {
		t.Fatalf("test fault changed configuration body length: %d -> %d", len(original), len(fault))
	}
	path, err := reader.BlobPath(state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	replaceCapturedPolicyManagedBody(t, path, fault)
}

func putCapturedPolicyManagedFaultBlob(t *testing.T, reader *store.Store, wire []byte) store.ContentRef {
	t.Helper()
	expected := store.ContentRef{BlobRef: fmt.Sprintf("sha256:%x", sha256.Sum256(wire)), ByteLength: int64(len(wire))}
	path, err := reader.BlobPath(expected)
	if err != nil {
		t.Fatal(err)
	}
	prior, err := os.Lstat(path)
	created := errors.Is(err, os.ErrNotExist)
	if err != nil && !created || err == nil && !prior.Mode().IsRegular() {
		t.Fatal("owned fault blob preimage", err)
	}
	shard := filepath.Dir(path)
	priorShard, err := os.Lstat(shard)
	createdShard := errors.Is(err, os.ErrNotExist)
	if err != nil && !createdShard || err == nil && !priorShard.IsDir() {
		t.Fatal("owned fault shard preimage", err)
	}
	ref, err := reader.PutBlob(wire)
	if err != nil || ref != expected {
		t.Fatalf("owned fault blob publication: ref=%+v err=%v", ref, err)
	}
	if created {
		published, err := os.Lstat(path)
		if err != nil || !published.Mode().IsRegular() {
			t.Fatal("owned fault blob publication mode", err)
		}
		t.Cleanup(func() {
			if t.Failed() {
				return
			}
			current, err := os.Lstat(path)
			if err != nil || !current.Mode().IsRegular() || current.Mode() != published.Mode() {
				t.Error("owned fault blob changed before cleanup", err)
				return
			}
			body, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(body, wire) {
				t.Error("owned fault blob bytes changed before cleanup", err)
				return
			}
			if err := os.Remove(path); err != nil {
				t.Error("remove exactly owned fault blob", err)
				return
			}
			if createdShard {
				if err := os.Remove(shard); err != nil {
					t.Error("remove exactly owned empty fault shard", err)
				}
			}
		})
	}
	return ref
}

func replaceCapturedPolicyManagedBody(t *testing.T, path string, fault []byte) {
	t.Helper()
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(fault) != len(original) {
		t.Fatal("managed-body fault changed required length")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatal("test-owned configuration fault path", err)
	}
	replace := func(wire []byte) error {
		if err := os.Remove(path); err != nil {
			return err
		}
		if err := os.WriteFile(path, wire, info.Mode().Perm()); err != nil {
			return err
		}
		return os.Chmod(path, info.Mode())
	}
	if err := replace(fault); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if t.Failed() {
			return
		}
		current, err := os.Lstat(path)
		if err != nil || !current.Mode().IsRegular() || current.Mode() != info.Mode() {
			t.Error("owned body fault changed before restoration", err)
			return
		}
		body, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(body, fault) {
			t.Error("owned body fault bytes changed before restoration", err)
			return
		}
		if err := replace(original); err != nil {
			t.Error("restore owned configuration body fault", err)
		}
	})
}
