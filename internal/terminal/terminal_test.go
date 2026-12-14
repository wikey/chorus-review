package terminal

import (
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func ref(n string) store.ContentRef {
	return store.ContentRef{BlobRef: "sha256:" + n, ByteLength: int64(len(n))}
}

func TestBuildMatrixPreservesRowsAndComputesCoverage(t *testing.T) {
	response := DispositionResponse{
		DispositionResponseSchema: DispositionSchema, ImplementationBriefRef: ImplementationBriefRef,
		Elements: []Row{
			{ElementRef: "element-000002", Disposition: "partially_implemented", Citations: []Citation{}, RemainingRisks: []Risk{{RiskRef: "risk-000001", Statement: "remain", Citations: []Citation{}}}, IntroducedRisks: []Risk{}},
			{ElementRef: "element-000002", Disposition: "deferred", Citations: []Citation{}, RemainingRisks: []Risk{}, IntroducedRisks: []Risk{}},
			{ElementRef: "element-000099", Disposition: "skipped", Citations: []Citation{}, RemainingRisks: []Risk{}, IntroducedRisks: []Risk{}},
		},
		RevisedArtifactRefs: []Citation{}, DiffRefs: []Citation{},
	}
	matrix, err := BuildMatrix([]string{"element-000001", "element-000002"}, ref("a"), ref("b"), response)
	if err != nil {
		t.Fatal(err)
	}
	want := Coverage{ExpectedCount: 2, ReceivedCount: 3, MissingElementRefs: []string{"element-000001"}, DuplicateElementRefs: []string{"element-000002"}, UnknownElementRefs: []string{"element-000099"}, Complete: false}
	if !reflect.DeepEqual(matrix.Coverage, want) {
		t.Fatalf("coverage=%+v want=%+v", matrix.Coverage, want)
	}
	if len(matrix.Elements) != 3 || matrix.Elements[0].Disposition != "partially_implemented" {
		t.Fatalf("rows not preserved: %+v", matrix.Elements)
	}
}

func TestBuildMatrixCompleteIncludesEmptyBrief(t *testing.T) {
	for _, tc := range []struct {
		name     string
		expected []string
		rows     []Row
	}{
		{"empty", []string{}, []Row{}},
		{"one", []string{"element-000001"}, []Row{{ElementRef: "element-000001", Disposition: "implemented", Citations: []Citation{}, RemainingRisks: []Risk{}, IntroducedRisks: []Risk{}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			matrix, err := BuildMatrix(tc.expected, ref("a"), ref("b"), DispositionResponse{DispositionResponseSchema: DispositionSchema, ImplementationBriefRef: ImplementationBriefRef, Elements: tc.rows, RevisedArtifactRefs: []Citation{}, DiffRefs: []Citation{}})
			if err != nil || !matrix.Coverage.Complete {
				t.Fatalf("matrix=%+v err=%v", matrix, err)
			}
		})
	}
}

func TestRiskIndexAndTerminalAdmission(t *testing.T) {
	matrix := Matrix{Elements: []Row{
		{RemainingRisks: []Risk{{RiskRef: "risk-000001", Statement: "one"}, {RiskRef: "risk-000002", Statement: "two"}}},
		{IntroducedRisks: []Risk{{RiskRef: "risk-000002", Statement: "duplicate"}}},
	}}
	_, unique, duplicate := RiskIndex(matrix)
	if !reflect.DeepEqual(unique, []string{"risk-000001"}) || !reflect.DeepEqual(duplicate, []string{"risk-000002"}) {
		t.Fatalf("unique=%v duplicate=%v", unique, duplicate)
	}
	evidence := []TypedArtifactRef{{ArtifactType: "brief", Content: ref("a")}}
	valid := TerminalResponse{TerminalResponseSchema: TerminalResponseSchema, Disposition: "completed_with_risk", Rationale: "accepted", AcceptedRiskRefs: []string{"risk-000001"}, EvidenceRefs: evidence}
	if err := ValidateTerminal(valid, unique, evidence); err != nil {
		t.Fatal(err)
	}
	for _, disposition := range []string{"completed", "deferred", "unresolved", "failed", "cancelled"} {
		response := TerminalResponse{TerminalResponseSchema: TerminalResponseSchema, Disposition: disposition, Rationale: "operator disposition", AcceptedRiskRefs: []string{}, EvidenceRefs: []TypedArtifactRef{}}
		if err := ValidateTerminal(response, unique, evidence); err != nil {
			t.Fatalf("%s: %v", disposition, err)
		}
	}
	invalid := []TerminalResponse{
		{TerminalResponseSchema: TerminalResponseSchema, Disposition: "completed", Rationale: "x", AcceptedRiskRefs: []string{"risk-000001"}, EvidenceRefs: []TypedArtifactRef{}},
		{TerminalResponseSchema: TerminalResponseSchema, Disposition: "completed_with_risk", Rationale: "x", AcceptedRiskRefs: []string{"risk-000002"}, EvidenceRefs: []TypedArtifactRef{}},
		{TerminalResponseSchema: TerminalResponseSchema, Disposition: "completed_with_risk", Rationale: "x", AcceptedRiskRefs: []string{"risk-1"}, EvidenceRefs: []TypedArtifactRef{}},
		{TerminalResponseSchema: TerminalResponseSchema, Disposition: "failed", Rationale: "x", AcceptedRiskRefs: []string{}, EvidenceRefs: []TypedArtifactRef{{ArtifactType: "other", Content: ref("z")}}},
		{TerminalResponseSchema: TerminalResponseSchema, Disposition: "failed", Rationale: "x", AcceptedRiskRefs: []string{}, EvidenceRefs: []TypedArtifactRef{evidence[0], evidence[0]}},
	}
	for i, response := range invalid {
		if err := ValidateTerminal(response, unique, evidence); err == nil {
			t.Fatalf("invalid response %d accepted", i)
		}
	}
}

func TestDispositionIdentityAndCitationsAreStrict(t *testing.T) {
	_, err := BuildMatrix(nil, ref("a"), ref("b"), DispositionResponse{DispositionResponseSchema: DispositionSchema, ImplementationBriefRef: "dispatch-000001"})
	if err == nil {
		t.Fatal("wrong brief identity accepted")
	}
	_, err = BuildMatrix(nil, ref("a"), ref("b"), DispositionResponse{DispositionResponseSchema: DispositionSchema, ImplementationBriefRef: ImplementationBriefRef, Elements: []Row{}, RevisedArtifactRefs: []Citation{{Kind: "url", Value: "x"}}, DiffRefs: []Citation{}})
	if err == nil {
		t.Fatal("invalid citation accepted")
	}
	_, err = BuildMatrix([]string{"element-000001"}, ref("a"), ref("b"), DispositionResponse{DispositionResponseSchema: DispositionSchema, ImplementationBriefRef: ImplementationBriefRef, Elements: []Row{{ElementRef: "element-1", Disposition: "implemented", Citations: []Citation{}, RemainingRisks: []Risk{}, IntroducedRisks: []Risk{}}}, RevisedArtifactRefs: []Citation{}, DiffRefs: []Citation{}})
	if err == nil {
		t.Fatal("invalid element ref accepted")
	}
	_, err = BuildMatrix(nil, ref("a"), ref("b"), DispositionResponse{DispositionResponseSchema: DispositionSchema, ImplementationBriefRef: ImplementationBriefRef, Elements: []Row{{ElementRef: "element-000099", Disposition: "deferred", Citations: []Citation{}, RemainingRisks: []Risk{{RiskRef: "risk-1", Statement: "invalid ref", Citations: []Citation{}}}, IntroducedRisks: []Risk{}}}, RevisedArtifactRefs: []Citation{}, DiffRefs: []Citation{}})
	if err == nil {
		t.Fatal("invalid risk ref accepted")
	}
}
