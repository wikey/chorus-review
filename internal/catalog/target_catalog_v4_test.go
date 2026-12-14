package catalog

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
)

func TestTargetCatalogV4IsAdditiveStrictAndEnvironmentFree(t *testing.T) {
	data, err := os.ReadFile("testdata/target-catalog-v4.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var candidate any
	if err = yaml.Unmarshal(data, &candidate); err != nil {
		t.Fatal(err)
	}
	schema, err := jsonschema.NewCompiler().Compile(productPath(t, "schemas/target-catalog-v4.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = schema.Validate(normalizeYAML(candidate)); err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeTargetCatalogV4ForSource(data, TargetCatalogSourceVerifiedFixture)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.CatalogVersion != 4 || len(decoded.Clients) != 1 || decoded.Clients[0].Environment != nil || decoded.Clients[0].HermeticControls != nil || decoded.Clients[0].ClientDeclaredControls == nil {
		t.Fatalf("catalog v4 = %#v", decoded)
	}
	for label, body := range map[string]string{
		"environment":       strings.Replace(string(data), "    client_declared_controls: {}", "    environment: []\n    client_declared_controls: {}", 1),
		"hermetic":          strings.Replace(string(data), "    client_declared_controls: {}", "    hermetic_controls: {}\n    client_declared_controls: {}", 1),
		"missing_controls":  strings.Replace(string(data), "    client_declared_controls: {}\n", "", 1),
		"credential_source": strings.Replace(string(data), "    client_options: {}", "    client_options: {}\n    credential_source: ambient", 1),
	} {
		if _, err = DecodeTargetCatalogV4ForSource([]byte(body), TargetCatalogSourceVerifiedFixture); err == nil {
			t.Fatalf("catalog v4 %s was admitted", label)
		}
	}
	if _, err := DecodeTargetCatalogV4ForSource(controlledCatalogV3("/bin/true"), TargetCatalogSourceUser); err == nil {
		t.Fatal("current target decoder admitted predecessor catalog")
	}
}

func TestTargetCatalogV4SourceBoundaryAndExactScaffold(t *testing.T) {
	for name, data := range map[string][]byte{
		"exact":    []byte("catalog_version: 4\nclients: []\naliases: []\n"),
		"comments": []byte("# editable scaffold\naliases: []\ncatalog_version: 4\nclients: [] # configure routes\n"),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeTargetCatalogV4ForSource(data, TargetCatalogSourceUser); !errors.Is(err, ErrUnconfiguredTargetCatalog) {
				t.Fatalf("scaffold classification = %v", err)
			}
		})
	}
	for name, data := range map[string][]byte{
		"omitted clients": []byte("catalog_version: 4\naliases: []\n"),
		"null clients":    []byte("catalog_version: 4\nclients: null\naliases: []\n"),
		"one empty side":  []byte("catalog_version: 4\nclients: []\naliases:\n  - {alias: x, realization: {}}\n"),
		"wrong version":   []byte("catalog_version: 3\nclients: []\naliases: []\n"),
		"unknown field":   []byte("catalog_version: 4\nclients: []\naliases: []\nsecret: value\n"),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := DecodeTargetCatalogV4ForSource(data, TargetCatalogSourceUser)
			if err == nil || errors.Is(err, ErrUnconfiguredTargetCatalog) {
				t.Fatalf("ordinary invalid catalog classification = %v", err)
			}
		})
	}

	external := controlledCatalogV4("/bin/true")
	if _, err := DecodeTargetCatalogV4ForSource(external, TargetCatalogSourceUser); err != nil {
		t.Fatalf("ordinary external target rejected: %v", err)
	}
	fixture, err := os.ReadFile("../../packaging/assets/fixture-target-catalog.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = DecodeTargetCatalogV4ForSource(fixture, TargetCatalogSourceUser); err == nil || !strings.Contains(err.Error(), "in_process_fixture") {
		t.Fatalf("fixture wiring admitted from user catalog: %v", err)
	}
	if _, err = DecodeTargetCatalogV4ForSource(fixture, TargetCatalogSourceVerifiedFixture); err != nil {
		t.Fatalf("verified fixture catalog rejected: %v", err)
	}
	fixtureWithProvider := []byte(strings.Replace(string(fixture), "      model: managed-generalist-v1", "      provider: forbidden\n      model: managed-generalist-v1", 1))
	if _, err = DecodeTargetCatalogV4ForSource(fixtureWithProvider, TargetCatalogSourceVerifiedFixture); err == nil {
		t.Fatal("fixture catalog with provider authority accepted")
	}
}
