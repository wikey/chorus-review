package catalog

import (
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestDecodeRootConfigurationV1StrictPathsAndLiteralValues(t *testing.T) {
	base := `configuration_version: 1
profiles_catalog: profiles.yaml
focuses_catalog: focuses.yaml
prompts_catalog: prompts.yaml
target_catalog: target-catalog.yaml
storage_root: /var/lib/chorus-review/runs
`
	got, err := DecodeRootConfigurationV1([]byte(base))
	if err != nil {
		t.Fatal(err)
	}
	if got.ProfilesCatalog != "profiles.yaml" || got.StorageRoot != "/var/lib/chorus-review/runs" {
		t.Fatalf("root configuration = %#v", got)
	}
	for name, test := range map[string]struct {
		yaml string
		want string
	}{
		"shell style":        {yaml: "${PROFILE_ROOT}/profiles.yaml", want: "${PROFILE_ROOT}/profiles.yaml"},
		"template style":     {yaml: `"{{PROFILE_ROOT}}/profiles.yaml"`, want: "{{PROFILE_ROOT}}/profiles.yaml"},
		"percent style":      {yaml: `"%{PROFILE_ROOT}/profiles.yaml"`, want: "%{PROFILE_ROOT}/profiles.yaml"},
		"malformed template": {yaml: "${PROFILE_ROOT/profiles.yaml", want: "${PROFILE_ROOT/profiles.yaml"},
	} {
		t.Run("literal "+name, func(t *testing.T) {
			candidate := strings.Replace(base, "profiles.yaml", test.yaml, 1)
			decoded, decodeErr := DecodeRootConfigurationV1([]byte(candidate))
			if decodeErr != nil || decoded.ProfilesCatalog != test.want {
				t.Fatalf("interpolation-looking value was not literal: %#v, %v", decoded, decodeErr)
			}
		})
	}
	literalMergeToken := strings.Replace(base, "profiles.yaml", `"<<"`, 1)
	if got, err = DecodeRootConfigurationV1([]byte(literalMergeToken)); err != nil || got.ProfilesCatalog != "<<" {
		t.Fatalf("quoted merge-looking value was not literal: %#v, %v", got, err)
	}
	for name, input := range map[string]string{
		"unknown":          base + "extra: true\n",
		"duplicate":        base + "storage_root: /other\n",
		"anchor":           strings.Replace(base, "profiles.yaml", "&p profiles.yaml", 1),
		"alias":            strings.Replace(base, "focuses.yaml", "*p", 1),
		"merge":            base + "<<: {extra: true}\n",
		"trailing":         base + "---\n{}\n",
		"absolute catalog": strings.Replace(base, "profiles.yaml", "/profiles.yaml", 1),
		"escape":           strings.Replace(base, "profiles.yaml", "../profiles.yaml", 1),
		"unclean":          strings.Replace(base, "profiles.yaml", "catalogs/../profiles.yaml", 1),
		"backslash":        strings.Replace(base, "profiles.yaml", `catalogs\profiles.yaml`, 1),
		"uri":              strings.Replace(base, "profiles.yaml", "file:profiles.yaml", 1),
		"glob":             strings.Replace(base, "profiles.yaml", "*.yaml", 1),
		"relative storage": strings.Replace(base, "/var/lib/chorus-review/runs", "runs", 1),
		"tagged scalar":    strings.Replace(base, "profiles.yaml", "!dynamic profiles.yaml", 1),
		"tagged mapping":   "!dynamic\n" + base,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeRootConfigurationV1([]byte(input)); err == nil {
				t.Fatal("invalid root configuration accepted")
			}
		})
	}
	t.Run("tagged sequence", func(t *testing.T) {
		var decoded struct {
			Values []string `yaml:"values"`
		}
		if err := decodeStrictYAML([]byte("values: !dynamic []\n"), &decoded); err == nil {
			t.Fatal("dynamically tagged sequence accepted")
		}
	})
}

// Pin the canonical source independently of generated seeds and retain every
// Review role, target and control binding while downstream semantics change.
func TestEditableSourceProfilesRetainAccepted040Identity(t *testing.T) {
	raw, err := os.ReadFile(productPath(t, "config/review-semantics-source/profiles.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if hash := fmt.Sprintf("%x", sha256.Sum256(raw)); hash != "75290cdb3925fd3dc7cf300c09bcebda179489f5cb091760068b245a8b5b2dc8" {
		t.Fatalf("independently frozen v4 canonical profiles changed: %s", hash)
	}
	canonical, err := DecodeProfileCatalogV4(raw, SemanticSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string][]string{
		"aria":      {"generalist:generalist-primary"},
		"contrasto": {"systems_architect:systems-architect-primary", "product_manager:product-manager-primary", "documentation_writer:documentation-writer-primary", "qa_contracts_engineer:qa-contracts-primary", "runtime_reliability_engineer:runtime-reliability-primary", "radical_pragmatist:radical-pragmatist-primary"},
		"ode":       {"security_researcher:security-research-primary", "product_manager:product-manager-primary", "documentation_writer:documentation-writer-primary", "qa_contracts_engineer:qa-contracts-primary", "runtime_reliability_engineer:runtime-reliability-primary", "radical_pragmatist:radical-pragmatist-primary", "systems_architect:systems-architect-primary", "engineering_manager:engineering-manager-primary"},
	}
	if len(canonical.Profiles) != len(expected) {
		t.Fatalf("canonical profile count %d", len(canonical.Profiles))
	}
	for _, p := range canonical.Profiles {
		roles := expected[p.ProfileID]
		if len(p.ReviewChorus.Roles) != len(roles) {
			t.Fatalf("Review roster changed for %s", p.ProfileID)
		}
		for i, role := range p.ReviewChorus.Roles {
			if role.RoleID+":"+strings.Join(role.OrderedTargetAliases, ",") != roles[i] || role.Instruction == "" {
				t.Fatalf("Review role or target changed for %s at %d", p.ProfileID, i)
			}
		}
		if p.PromptRefs.ReviewControlDisplay.PromptID != "review-control-display" {
			t.Fatalf("Review control identity changed: %s", p.ProfileID)
		}
	}
}

func TestReviewBundleV1HasNoStorageAuthority(t *testing.T) {
	data := []byte(`review_bundle_version: 1
source_base_dir: /work/sources
sources:
  - {source_ref: spec, artifact_role: spec, file: spec.md}
  - {source_ref: plan, artifact_role: plan, blob_ref: "sha256:abc"}
goal_contract: {type: speckit, source_ref: spec}
`)
	value, err := DecodeReviewBundleV1(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(value.Sources) != 2 || value.Sources[0].SourceRef != "spec" || value.Sources[1].SourceRef != "plan" {
		t.Fatalf("source order changed: %#v", value.Sources)
	}
	uncleanPath := []byte(strings.Replace(string(data), "file: spec.md", "file: docs/../spec.md", 1))
	if value, err := DecodeReviewBundleV1(uncleanPath); err != nil || value.Sources[0].File != "docs/../spec.md" {
		t.Fatalf("predecessor-valid source path semantics changed: %#v, %v", value, err)
	}
	for name, input := range map[string][]byte{
		"storage":           append(append([]byte{}, data...), []byte("storage_root: /tmp/runs\n")...),
		"source map":        []byte(strings.Replace(string(data), "review_bundle_version", "source_map_version", 1)),
		"version":           []byte(strings.Replace(string(data), "review_bundle_version: 1", "review_bundle_version: 2", 1)),
		"both":              []byte(strings.Replace(string(data), "file: spec.md", "file: spec.md, blob_ref: sha256:def", 1)),
		"neither":           []byte(strings.Replace(string(data), "file: spec.md", "file: ''", 1)),
		"duplicate source":  []byte(strings.Replace(string(data), "source_ref: plan", "source_ref: spec", 1)),
		"dangling binding":  []byte(strings.Replace(string(data), "source_ref: spec}\n", "source_ref: absent}\n", 1)),
		"support domain":    []byte(strings.Replace(string(data), "type: speckit", "type: Invalid", 1)),
		"relative base":     []byte(strings.Replace(string(data), "/work/sources", "sources", 1)),
		"unknown field":     append(append([]byte{}, data...), []byte("unknown: true\n")...),
		"anchor":            []byte(strings.Replace(string(data), "source_ref: spec", "source_ref: &id spec", 1)),
		"trailing document": append(append([]byte{}, data...), []byte("---\n{}\n")...),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeReviewBundleV1(input); err == nil {
				t.Fatal("invalid Review Bundle accepted")
			}
		})
	}
	var tooMany strings.Builder
	tooMany.WriteString("review_bundle_version: 1\nsource_base_dir: /work\nsources:\n")
	for index := 0; index <= MaxPresentedSources; index++ {
		fmt.Fprintf(&tooMany, "  - {source_ref: source-%d, artifact_role: spec, file: source-%d.md}\n", index, index)
	}
	if _, err := DecodeReviewBundleV1([]byte(tooMany.String())); err == nil {
		t.Fatal("over-capacity Review Bundle accepted")
	}
}

func TestPromptKindOrderAndConfigurationOriginRelation(t *testing.T) {
	// Current enabled order/capture is checked by the V3 preparation tests.
	// Keep the complete closed prompt-kind vocabulary and origin relation here.
	for _, kind := range []PromptKind{PromptKindPersona, PromptKindReview, PromptKindFocus, PromptKindReviewControlDisplay, PromptKindGrouping, PromptKindFramingBallot, PromptKindDecisionFrameDisplay, PromptKindOptionGeneration, PromptKindOptionEvaluation, PromptKindOptionChoiceDisplay, PromptKindImplementationDispositionDisplay, PromptKindTerminalResponseDisplay} {
		if err := kind.Validate(); err != nil {
			t.Fatal(err)
		}
	}
	if err := PromptKind("dynamic").Validate(); err == nil {
		t.Fatal("dynamic prompt kind accepted")
	}
	if err := TargetCatalogSourceUser.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := TargetCatalogSourceVerifiedFixture.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := TargetCatalogSource("installed_default").Validate(); err == nil {
		t.Fatal("unknown target catalog source accepted")
	}

	ref := func(value string) store.ContentRef {
		return store.ContentRef{BlobRef: "sha256:" + strings.Repeat(value, 64), ByteLength: 1}
	}
	valid := []ConfigurationOriginV1{
		{OriginID: "configuration-origin-000001", InputKind: ConfigurationInputRoot, OriginClass: OriginClassUser, AbsolutePath: "/home/user/config.yaml", ContentRef: ref("1")},
		{OriginID: "configuration-origin-000002", InputKind: ConfigurationInputProfileCatalog, OriginClass: OriginClassManagedFixture, BundleMemberPath: "share/chorus-review/config/managed-fixture/profiles.yaml", ContentRef: ref("2")},
		{OriginID: "configuration-origin-000003", InputKind: ConfigurationInputTargetCatalog, OriginClass: OriginClassVerifiedFixture, BundleMemberPath: "share/chorus-review/config/managed-fixture/targets.yaml", ContentRef: ref("3")},
		{OriginID: "configuration-origin-000004", InputKind: ConfigurationInputReviewBundle, OriginClass: OriginClassPresented, AbsolutePath: "/work/review-bundle.yaml", ContentRef: ref("4")},
	}
	for _, origin := range valid {
		if err := origin.Validate(); err != nil {
			t.Fatalf("valid origin %#v: %v", origin, err)
		}
	}
	for name, origin := range map[string]ConfigurationOriginV1{
		"runner member": {OriginID: "configuration-origin-000001", InputKind: "runner_member", OriginClass: OriginClassManagedFixture, BundleMemberPath: "member", ContentRef: ref("5")},
		"both locators": {OriginID: "configuration-origin-000001", InputKind: ConfigurationInputPrompt, OriginClass: OriginClassUser, AbsolutePath: "/a", BundleMemberPath: "a", ContentRef: ref("5")},
		"wrong class":   {OriginID: "configuration-origin-000001", InputKind: ConfigurationInputReviewBundle, OriginClass: OriginClassUser, AbsolutePath: "/a", ContentRef: ref("5")},
		"zero ordinal":  {OriginID: "configuration-origin-000000", InputKind: ConfigurationInputRoot, OriginClass: OriginClassUser, AbsolutePath: "/a", ContentRef: ref("5")},
		"bad content":   {OriginID: "configuration-origin-000001", InputKind: ConfigurationInputRoot, OriginClass: OriginClassUser, AbsolutePath: "/a", ContentRef: store.ContentRef{BlobRef: "sha256:x", ByteLength: 1}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := origin.Validate(); err == nil {
				t.Fatal("invalid origin accepted")
			}
		})
	}
}
