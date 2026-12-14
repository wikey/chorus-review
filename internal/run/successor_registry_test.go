package run

import (
	"encoding/json"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	productschema "github.com/wikey/chorus-review/schemas"
)

func TestSuccessorArtifactRegistryIsClosedAndEmbedded(t *testing.T) {
	if len(SuccessorArtifacts) != 32 {
		t.Fatalf("successor registrations=%d", len(SuccessorArtifacts))
	}
	names, pairs := map[string]bool{}, map[string]bool{}
	for _, item := range SuccessorArtifacts {
		if item.Name == "" || item.ArtifactType == "" || item.Schema == "" || names[item.Name] || pairs[item.ArtifactType+"\x00"+item.Schema] {
			t.Fatalf("invalid or duplicate registration %#v", item)
		}
		names[item.Name], pairs[item.ArtifactType+"\x00"+item.Schema] = true, true
		data, err := productschema.Read(item.Schema)
		if err != nil || !json.Valid(data) {
			t.Fatalf("embedded %s: %v", item.Schema, err)
		}
		var document map[string]any
		_ = json.Unmarshal(data, &document)
		if closed, ok := document["additionalProperties"].(bool); !ok || closed {
			t.Fatalf("successor schema %s does not close its root", item.Schema)
		}
		if _, err = jsonschema.NewCompiler().Compile("../../schemas/" + item.Schema); err != nil {
			t.Fatalf("compile %s: %v", item.Schema, err)
		}
	}
	if !pairs[nativeOnwardCatalogFactsSchema+"\x00onward-overlap-facts-v2.schema.json"] {
		t.Fatal("missing catalog onward facts contract")
	}
}
