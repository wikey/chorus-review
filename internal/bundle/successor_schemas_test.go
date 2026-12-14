package bundle

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	productschemas "github.com/wikey/chorus-review/schemas"
)

func TestFrozenSuccessorSchemasCompileAndEmbed(t *testing.T) {
	names := []string{
		"bundle-manifest-v2.schema.json",
		"state-v5.schema.json",
		"configuration-resolution-v6.schema.json",
		"fork-construction-v2.schema.json",
		"executor-request-v7.schema.json",
		"model-call-context-binding-v2.schema.json",
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			data, err := productschemas.Read(name)
			if err != nil || len(data) == 0 {
				t.Fatalf("embedded schema: %v", err)
			}
			if _, err := jsonschema.NewCompiler().Compile("../../schemas/" + name); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestManifestV2SchemaRejectsNoncanonicalAndMisclassifiedMembers(t *testing.T) {
	schema, err := jsonschema.NewCompiler().Compile("../../schemas/bundle-manifest-v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(validManifest())
	if err != nil {
		t.Fatal(err)
	}
	var base map[string]any
	if err := json.Unmarshal(data, &base); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(map[string]any){
		"noncanonical path": func(value map[string]any) {
			value["members"].([]any)[0].(map[string]any)["path"] = "a/../b"
		},
		"binary mode": func(value map[string]any) {
			for _, member := range value["members"].([]any) {
				if member.(map[string]any)["kind"] == "binary" {
					member.(map[string]any)["mode"] = "0644"
				}
			}
		},
		"reserved path reclassified": func(value map[string]any) {
			for _, member := range value["members"].([]any) {
				if member.(map[string]any)["path"] == "LICENSE" {
					member.(map[string]any)["kind"] = "support"
				}
			}
		},
		"duplicate member": func(value map[string]any) {
			members := value["members"].([]any)
			value["members"] = append(members, members[0])
		},
	} {
		t.Run(name, func(t *testing.T) {
			candidate := cloneJSONMap(t, base)
			mutate(candidate)
			if err := schema.Validate(candidate); err == nil {
				t.Fatal("invalid manifest satisfied published schema")
			}
		})
	}
}

func TestReleaseBundleSupportPathsStayClosed(t *testing.T) {
	schema, err := jsonschema.NewCompiler().Compile("../../schemas/bundle-manifest-v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	validateSchema := func(t *testing.T, manifest ManifestV2) error {
		t.Helper()
		data, err := json.Marshal(manifest)
		if err != nil {
			t.Fatal(err)
		}
		var wire any
		if err = json.Unmarshal(data, &wire); err != nil {
			t.Fatal(err)
		}
		return schema.Validate(wire)
	}
	for _, path := range []string{"README.md", "docs/agent-operating-instructions.md"} {
		for _, change := range []string{"arbitrary-path", "wrong-kind"} {
			t.Run(path+"/"+change, func(t *testing.T) {
				manifest := validManifest()
				i := slices.IndexFunc(manifest.Members, func(member Member) bool { return member.Path == path })
				if i < 0 || manifest.Members[i].Kind != "support" {
					t.Fatalf("reviewed support member missing or misclassified: %s", path)
				}
				member := &manifest.Members[i]
				if change == "arbitrary-path" {
					member.Path = "docs/unreviewed.md"
				} else {
					member.Kind = "catalog"
				}
				layout := validLayout()
				layout.Members = append(layout.Members, LayoutMember{SourcePath: path, SourceByteLength: member.ByteLength, SourceSHA256: member.SHA256, BundlePath: member.Path, Kind: member.Kind, Mode: member.Mode})
				if err := layout.Validate(); err == nil {
					t.Error("layout admitted an unapproved path or classification")
				}
				SortMembers(manifest.Members)
				if err := manifest.Validate(); err == nil {
					t.Error("manifest admitted an unapproved path or classification")
				}
				if err := validateSchema(t, manifest); err == nil {
					t.Error("schema admitted an unapproved path or classification")
				}
			})
		}
	}
}

func TestFrozenFixtureExecutionBindingShape(t *testing.T) {
	wantRequired := []any{"target_catalog_source", "target_catalog_ref", "manifest_ref", "behavior_identity"}
	wantProperties := []string{"behavior_identity", "manifest_ref", "target_catalog_ref", "target_catalog_source"}
	for _, name := range []string{"configuration-resolution-v6.schema.json", "executor-request-v7.schema.json"} {
		t.Run(name, func(t *testing.T) {
			data, err := productschemas.Read(name)
			if err != nil {
				t.Fatal(err)
			}
			var schema map[string]any
			if err := json.Unmarshal(data, &schema); err != nil {
				t.Fatal(err)
			}
			binding := schema["$defs"].(map[string]any)["fixtureExecutionBinding"].(map[string]any)
			if !reflect.DeepEqual(binding["required"], wantRequired) || binding["additionalProperties"] != false {
				t.Fatalf("binding contract changed: %#v", binding)
			}
			properties := binding["properties"].(map[string]any)
			var names []string
			for property := range properties {
				names = append(names, property)
			}
			slices.Sort(names)
			if !reflect.DeepEqual(names, wantProperties) {
				t.Fatalf("binding properties=%v", names)
			}
			if properties["target_catalog_source"].(map[string]any)["const"] != "verified_fixture" || properties["behavior_identity"].(map[string]any)["const"] != ManagedFixtureBehaviorV1 {
				t.Fatalf("binding constants changed: %#v", properties)
			}
			conditional, err := json.Marshal(schema["allOf"])
			if err != nil || !bytes.Contains(conditional, []byte(`"then":{"required":["fixture_execution_binding"]}`)) || !bytes.Contains(conditional, []byte(`"else":{"not":{"required":["fixture_execution_binding"]}}`)) {
				t.Fatalf("fixture binding conditional changed: %s %v", conditional, err)
			}
			wantDiscriminator := `"target_catalog_source":{"const":"verified_fixture"}`
			if name == "executor-request-v7.schema.json" {
				wantDiscriminator = `"wiring_kind":{"const":"in_process_fixture"}`
			}
			if !bytes.Contains(conditional, []byte(wantDiscriminator)) {
				t.Fatalf("fixture binding discriminator changed: %s", conditional)
			}
		})
	}
}

func TestFrozenSuccessorSchemaVersionOnlyAndCaptureDeltas(t *testing.T) {
	state := readSchemaObject(t, "state-v5.schema.json")
	stateProperties := state["properties"].(map[string]any)
	if stateProperties["state_schema"].(map[string]any)["const"] != "chorus-review.state.v5" {
		t.Fatal("state v5 identity changed")
	}
	configuration := stateProperties["configuration"].(map[string]any)["properties"].(map[string]any)
	catalogs := configuration["catalogs"].(map[string]any)
	if !reflect.DeepEqual(catalogs["required"], []any{"review_profiles", "target_catalog", "focuses", "prompts", "root_configuration"}) {
		t.Fatalf("state catalog closure changed: %#v", catalogs["required"])
	}
	sourcePackage := stateProperties["source_package"].(map[string]any)
	sourceProperties := sourcePackage["properties"].(map[string]any)
	if sourceProperties["review_bundle_content"] == nil || sourceProperties["source_map_content"] != nil {
		t.Fatal("state source package did not replace source map with Review Bundle")
	}

	resolution := readSchemaObject(t, "configuration-resolution-v6.schema.json")
	resolutionProperties := resolution["properties"].(map[string]any)
	for _, name := range []string{"root_configuration_ref", "semantic_source_class", "origins", "prompt_catalog_ref", "prompt_bindings", "review_bundle_ref", "target_catalog_source"} {
		if resolutionProperties[name] == nil {
			t.Fatalf("configuration resolution lacks %s", name)
		}
	}
	if resolutionProperties["configuration_resolution_schema"].(map[string]any)["const"] != "chorus-review.configuration-resolution.v6" {
		t.Fatal("configuration resolution v6 identity changed")
	}

	fork := readSchemaObject(t, "fork-construction-v2.schema.json")
	forkProperties := fork["properties"].(map[string]any)
	if forkProperties["construction_schema"].(map[string]any)["const"] != "chorus-review.fork-construction.v2" || forkProperties["inherited_review_bundle_ref"] == nil || forkProperties["inherited_source_map_ref"] != nil {
		t.Fatal("fork construction v2 delta changed")
	}

	request := readSchemaObject(t, "executor-request-v7.schema.json")
	requestProperties := request["properties"].(map[string]any)
	if requestProperties["schema_version"].(map[string]any)["const"] != float64(7) || requestProperties["request_schema"].(map[string]any)["const"] != "chorus-review.executor-request.v7" {
		t.Fatal("executor request v7 identity changed")
	}
	context := readSchemaObject(t, "model-call-context-binding-v2.schema.json")
	if context["properties"].(map[string]any)["binding_schema"].(map[string]any)["const"] != "chorus-review.model-call-context-binding.v2" {
		t.Fatal("model-call context binding v2 identity changed")
	}
}

func readSchemaObject(t *testing.T, name string) map[string]any {
	t.Helper()
	data, err := productschemas.Read(name)
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	return value
}
