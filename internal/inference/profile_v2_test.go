package inference

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
)

func TestLaunchProfileV2IsAdditiveStrictAndEnvironmentFree(t *testing.T) {
	raw, err := os.ReadFile("testdata/client-launch-profiles-v2.yaml")
	if err != nil {
		t.Fatal(err)
	}
	registration, err := DecodeRegistrationV2(raw)
	if err != nil {
		t.Fatal(err)
	}
	if registration.Schema != LaunchProfileRegistrationSchemaV2 || len(registration.Profiles) != 1 {
		t.Fatalf("registration = %#v", registration)
	}
	profile := registration.Profiles["fixture-v2"]
	if profile.Environment != nil || profile.HermeticControls != nil || profile.ClientDeclaredControls == nil {
		t.Fatalf("profile v2 shape = %#v", profile)
	}
	var candidate any
	if err = yaml.Unmarshal(raw, &candidate); err != nil {
		t.Fatal(err)
	}
	schema, err := jsonschema.NewCompiler().Compile("../../schemas/client-launch-profile-v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = schema.Validate(normalizeProfileYAML(candidate)); err != nil {
		t.Fatal(err)
	}
	for label, body := range map[string]string{
		"environment":      strings.Replace(string(raw), "    client_declared_controls: {}", "    environment: []\n    client_declared_controls: {}", 1),
		"hermetic":         strings.Replace(string(raw), "    client_declared_controls: {}", "    hermetic_controls: {}\n    client_declared_controls: {}", 1),
		"missing_controls": strings.Replace(string(raw), "    client_declared_controls: {}\n", "", 1),
		"null_controls":    strings.Replace(string(raw), "    client_declared_controls: {}", "    client_declared_controls: null", 1),
		"unknown":          strings.Replace(string(raw), "    client_options: {}", "    client_options: {}\n    credential_source: ambient", 1),
	} {
		if _, err = DecodeRegistrationV2([]byte(body)); err == nil {
			t.Fatalf("profile v2 %s was admitted", label)
		}
	}
	if predecessor, err := DecodeRegistration([]byte(validRegistration)); err != nil || predecessor.Schema != LaunchProfileRegistrationSchemaV1 {
		t.Fatalf("predecessor profile changed: %#v %v", predecessor, err)
	}
}

func normalizeProfileYAML(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := map[string]any{}
		for key, item := range typed {
			out[key] = normalizeProfileYAML(item)
		}
		return out
	case map[any]any:
		out := map[string]any{}
		for key, item := range typed {
			out[fmt.Sprint(key)] = normalizeProfileYAML(item)
		}
		return out
	case []any:
		for index, item := range typed {
			typed[index] = normalizeProfileYAML(item)
		}
	}
	return value
}
