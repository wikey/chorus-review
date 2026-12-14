package run

import (
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/request"
)

// These physical fault tests deliberately exercise the retained pre-V8 dispatch
// seam. Construct its inert contract explicitly; do not keep a retired stage
// producer alive merely to manufacture transport bytes for a chmod/touch client.
func historicalFaultContract(t *testing.T, artifact string, canonical []byte, target catalog.ResolvedTarget) request.ResponseContract {
	t.Helper()
	mapping, err := catalog.GenerationContractFor(artifact)
	if err != nil {
		t.Fatal(err)
	}
	enforcement, err := catalog.GenerationEnforcementFor(target, artifact)
	if err != nil {
		t.Fatal(err)
	}
	contract := request.ResponseContract{
		ArtifactType: artifact, SHA256: "sha256:" + mapping.CanonicalSHA256,
		ToolName: request.SubmitToolName, CanonicalSchema: append([]byte{}, canonical...),
		GenerationProjection: &request.GenerationProjection{
			ProjectionRef: mapping.ProjectionRef, CanonicalSHA256: "sha256:" + mapping.CanonicalSHA256,
			GenerationSchemaSHA256: "sha256:" + mapping.ProjectionSHA256,
			GenerationSchema:       append([]byte{}, mapping.ProjectionBytes...), Enforcement: enforcement,
		},
	}
	if err := request.ValidateResponseContract(contract, target); err != nil {
		t.Fatal(err)
	}
	return contract
}
