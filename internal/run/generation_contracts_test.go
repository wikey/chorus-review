package run

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

func TestSubmissionToolTransformationAndClientCacheIdentity(t *testing.T) {
	canonical, err := productschema.Read("v4-grouping-response-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	target := fixtureTargetV3(t, "client", "fixture-model-v1", "/bin/true", nil, 5000)
	contract := historicalFaultContract(t, catalog.GroupingArtifactType, canonical, target)
	for _, kind := range []string{inference.WiringMCPStdio, inference.WiringPiExtension, inference.WiringInProcessFixture} {
		transformation, err := requestTransformation(kind, contract.GenerationProjection.Enforcement)
		if err != nil || transformation.Name != "none" || transformation.Observability != "submission_record" {
			t.Fatalf("%s transformation = %#v, %v", kind, transformation, err)
		}
	}
	if _, err := requestTransformation(inference.WiringMCPStdio, "forced_tool"); err == nil {
		t.Fatal("illegal enforcement admitted")
	}
	if _, err := requestTransformation("http_polling", catalog.EnforcementSubmissionTool); err == nil {
		t.Fatal("unknown wiring kind admitted")
	}
	// Client-profile identity is checked at the current V8 request builder in
	// request.TestReviewV8RawIDAndContextBinding, not a retired stage producer.
	if next, ok := nextUnavailableTarget(true, 0, 2, 0); ok || next != 1 {
		t.Fatalf("zero-tolerance unavailable progressed: next=%d ok=%t", next, ok)
	}
	if next, ok := nextUnavailableTarget(true, 0, 2, 1); !ok || next != 1 {
		t.Fatalf("positive-tolerance runner did not select successor: next=%d ok=%t", next, ok)
	}
	if _, ok := nextUnavailableTarget(false, 0, 2, 1); ok {
		t.Fatal("non-unavailable result progressed")
	}
}

func TestGenerationIdentityMismatchStopsBeforeProcessLaunch(t *testing.T) {
	storage, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "launched")
	canonical, err := productschema.Read("v4-grouping-response-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	// The registered client is touch(1): any dispatch would create the marker.
	target := fixtureTargetV3(t, "fixture", "fixture-model-v1", "/usr/bin/touch", nil, 5000)
	target.Client.SubmissionWiring["argv"] = []any{"{client_executable}", marker}
	contract := historicalFaultContract(t, catalog.GroupingArtifactType, canonical, target)
	envelope := request.ExecutorRequestV5{SchemaVersion: 5, RequestSchema: request.ExecutorRequestSchemaV5, Target: target, ResponseContract: contract, RenderedRequest: []byte("prompt")}
	requestBytes, _ := json.Marshal(envelope)
	requestRef, err := storage.PutBlob(requestBytes)
	if err != nil {
		t.Fatal(err)
	}
	envelope.ResponseContract.GenerationProjection.GenerationSchemaSHA256 = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	result := executeStage(context.Background(), storage, stageCall{TaskRef: "task", StageRef: "framing", Role: "role", ContractType: catalog.GroupingArtifactType, Target: target, Contract: canonical}, envelope, requestBytes, requestRef)
	if result.Err == nil || result.Attempt.ProcessObservationRef != nil {
		t.Fatalf("mismatched projection reached process: %#v", result)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("process launch marker exists: %v", err)
	}
}
