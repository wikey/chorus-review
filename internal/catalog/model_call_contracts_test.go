package catalog

import (
	"bytes"
	"strings"
	"testing"

	productschema "github.com/wikey/chorus-review/schemas"
)

func TestBindingDerivedActiveResponseSchemaInventory(t *testing.T) {
	inventory, err := ActiveResponseSchemaInventory()
	if err != nil {
		t.Fatal(err)
	}
	if len(inventory) != 13 || len(ActiveModelCallContexts()) != 13 {
		t.Fatalf("inventory=%d contexts=%d", len(inventory), len(ActiveModelCallContexts()))
	}
	canonicals := map[string]bool{}
	foundRaw := false
	foundGeneral, foundAssigned, foundEvaluation, foundProblemCounsel := false, false, false, false
	for _, entry := range inventory {
		if entry.ContextRef == ContextFramingRawBallot {
			canonical, err := productschema.Read("raw-finding-ballot-response-v2.schema.json")
			if err != nil || !bytes.Equal(entry.CanonicalBytes, canonical) || entry.ProjectionRef != RawFindingBallotProjectionRef {
				t.Fatalf("active raw ballot did not keep its exact canonical/projection binding: %+v %v", entry, err)
			}
			foundRaw = true
		}
		if entry.ContextRef == ContextProblemCounsel {
			canonical, e := productschema.Read("problem-counsel-v2.schema.json")
			if e != nil || !bytes.Equal(entry.CanonicalBytes, canonical) || entry.ProjectionRef != ProblemCounselProjectionRef || len(entry.ProjectionObligations) == 0 {
				t.Fatalf("Problem Counsel lacks its described canonical/projection binding: %+v %v", entry, e)
			}
			foundProblemCounsel = true
		}
		if entry.ContextRef == ContextOptionCandidatesFramedGeneralV2 || entry.ContextRef == ContextOptionCandidatesFramedAssignedV2 || entry.ContextRef == ContextOptionEvaluationsV2 {
			name, projection := "framed-option-candidates-v2.schema.json", FramedOptionCandidatesGeneralProjectionRefV2
			if entry.ContextRef == ContextOptionCandidatesFramedAssignedV2 {
				projection = FramedOptionCandidatesAssignedProjectionRefV2
			}
			if entry.ContextRef == ContextOptionEvaluationsV2 {
				name, projection = "framed-option-evaluations-v2.schema.json", FramedOptionEvaluationsProjectionRefV2
			}
			canonical, e := productschema.Read(name)
			if e != nil || !bytes.Equal(entry.CanonicalBytes, canonical) || entry.ProjectionRef != projection || len(entry.ProjectionObligations) == 0 {
				t.Fatalf("framed Options context lacks exact canonical/projection binding: %+v %v", entry, e)
			}
			switch entry.ContextRef {
			case ContextOptionCandidatesFramedGeneralV2:
				foundGeneral = true
			case ContextOptionCandidatesFramedAssignedV2:
				foundAssigned = true
			case ContextOptionEvaluationsV2:
				foundEvaluation = true
			}
		}
		canonicals[entry.CanonicalSchema] = true
		if len(entry.CanonicalBytes) == 0 || len(entry.ProjectionBytes) == 0 {
			t.Fatalf("%s has empty schema bytes", entry.ContextRef)
		}
		if entry.ArtifactType == OptionCandidatesArtifactType || entry.ArtifactType == OptionEvaluationsArtifactType {
			if len(entry.ProjectionObligations) == 0 {
				t.Fatalf("%s has no projected obligations", entry.ContextRef)
			}
			for _, obligation := range entry.ProjectionObligations {
				if len(obligation.Conditions) != 0 {
					t.Fatalf("%s active conditional=%#v", entry.ContextRef, obligation)
				}
			}
		}
	}
	if len(canonicals) != 10 || !foundRaw || !foundProblemCounsel || !foundGeneral || !foundAssigned || !foundEvaluation {
		t.Fatalf("canonical documents=%d raw=%t ProblemCounsel=%t", len(canonicals), foundRaw, foundProblemCounsel)
	}
}

func TestNewBindingsCannotEscapeCompleteActiveResponseSchemaCoverage(t *testing.T) {
	baseline := len(ActiveModelCallContexts())
	contexts := []string{"uncovered.first.v1", "uncovered.second.v1"}
	for _, context := range contexts {
		staticBindingByContext[context] = staticBindingSeed{context + "-binding", GroupingArtifactType, "grouping-canonical-decoder.v1", "grouping-semantic-validator.v1", []string{"stage-prompt", "response-authority"}}
		defer delete(staticBindingByContext, context)
	}
	if len(ActiveModelCallContexts()) != baseline+len(contexts) {
		t.Fatal("new bindings did not enter active scope")
	}
	_, err := prepareActiveResponseSchemaInventory()
	if err == nil {
		t.Fatal("uncovered bindings passed active preparation")
	}
	message := err.Error()
	first, second := strings.Index(message, contexts[0]+":"), strings.Index(message, contexts[1]+":")
	if first < 0 || second < 0 || first >= second {
		t.Fatalf("diagnostics are incomplete or unordered: %s", message)
	}
}

func TestPolicyRefsPinCanonicalBytesAndCannotDriftSilently(t *testing.T) {
	for _, context := range []string{ContextReview, ContextGrouping, ContextFramingBallot, ContextOptionCandidatesImplicit, ContextOptionCandidatesGeneral, ContextOptionCandidatesAssigned, ContextOptionEvaluations} {
		policy, data, digest, err := SemanticPolicyForContext(context)
		if err != nil || policyDigestByRef[policy.PolicyRef] != digest || len(data) == 0 {
			t.Fatalf("%s policy=%#v digest=%q err=%v", context, policy, digest, err)
		}
		copyData := append([]byte{}, data...)
		copyData = append(copyData, ' ')
		if bytes.Equal(copyData, data) {
			t.Fatal("mutation did not change bytes")
		}
	}
	original := policyDigestByRef["grouping-semantic-policy.v1"]
	policyDigestByRef["grouping-semantic-policy.v1"] = "sha256:" + string(bytes.Repeat([]byte{'0'}, 64))
	defer func() { policyDigestByRef["grouping-semantic-policy.v1"] = original }()
	if _, _, _, err := SemanticPolicyForContext(ContextGrouping); err == nil {
		t.Fatal("policy bytes passed under stale golden identity")
	}
}
