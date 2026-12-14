package bundle

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	productconfig "github.com/wikey/chorus-review/config"
	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/pathcontract"
	"go.yaml.in/yaml/v3"
)

const LayoutSchemaV1 = "chorus-review.bundle-layout.v1"
const ManifestSchemaV2 = "chorus-review.bundle-manifest.v2"
const ManagedFixtureBehaviorV1 = "chorus-review.managed-fixture-behavior.v1"

type LayoutV1 struct {
	Schema        string         `json:"schema"`
	LayoutVersion int            `json:"layout_version"`
	Members       []LayoutMember `json:"members"`
}
type LayoutMember struct {
	SourcePath       string `json:"source_path"`
	SourceByteLength int64  `json:"source_byte_length"`
	SourceSHA256     string `json:"source_sha256"`
	BundlePath       string `json:"bundle_path"`
	Kind             string `json:"kind"`
	Mode             string `json:"mode"`
}
type ManifestV2 struct {
	Schema             string             `json:"schema"`
	LayoutVersion      int                `json:"layout_version"`
	Release            buildinfo.Identity `json:"release"`
	SourceLayoutSHA256 string             `json:"source_layout_sha256"`
	InstalledAssets    InstalledAssetsV2  `json:"installed_assets"`
	Members            []Member           `json:"members"`
}
type InstalledAssetsV2 struct {
	UserConfigurationSeed MemberGroup         `json:"user_configuration_seed"`
	ManagedFixture        ManagedFixtureGroup `json:"managed_fixture"`
	RunnerContracts       MemberGroup         `json:"runner_contracts"`
}
type MemberGroup struct {
	Members []string `json:"members"`
}
type ManagedFixtureGroup struct {
	BehaviorIdentity string   `json:"behavior_identity"`
	Members          []string `json:"members"`
}
type Member struct {
	Path       string `json:"path"`
	Kind       string `json:"kind"`
	ByteLength int64  `json:"byte_length"`
	Mode       string `json:"mode"`
	SHA256     string `json:"sha256"`
}

func CanonicalPath(value string) error {
	return pathcontract.CanonicalBundlePath(value)
}

var digestRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

func validDigest(s string) bool { return digestRE.MatchString(s) }

func (v LayoutV1) Validate() error {
	if v.Schema != LayoutSchemaV1 || v.LayoutVersion != 1 || len(v.Members) == 0 {
		return errors.New("invalid bundle layout identity")
	}
	sources, destinations := map[string]bool{}, map[string]bool{}
	for _, m := range v.Members {
		if CanonicalPath(m.SourcePath) != nil || CanonicalPath(m.BundlePath) != nil || sources[m.SourcePath] || destinations[m.BundlePath] {
			return fmt.Errorf("invalid or duplicate layout path %q", m.BundlePath)
		}
		if m.SourceByteLength < 0 || !validDigest(m.SourceSHA256) || m.Mode != "0644" || !layoutKinds[m.Kind] {
			return fmt.Errorf("invalid layout member %q", m.BundlePath)
		}
		if !allowedBundlePath(m.BundlePath, m.Kind) || m.BundlePath == "bin/chorus-review" {
			return errors.New("layout member is outside the closed bundle")
		}
		sources[m.SourcePath], destinations[m.BundlePath] = true, true
	}
	return nil
}

func (v ManifestV2) Validate() error {
	if v.Schema != ManifestSchemaV2 || v.LayoutVersion != 1 || !validDigest(v.SourceLayoutSHA256) || v.Release.ValidateRelease() != nil {
		return errors.New("invalid bundle manifest identity")
	}
	index, prior := map[string]Member{}, ""
	for _, m := range v.Members {
		if CanonicalPath(m.Path) != nil || index[m.Path].Path != "" || prior >= m.Path || m.ByteLength < 0 || !validDigest(m.SHA256) || !memberKinds[m.Kind] {
			return fmt.Errorf("invalid or unordered manifest member %q", m.Path)
		}
		want := "0644"
		if m.Kind == "binary" {
			want = "0755"
		}
		if m.Mode != want || !allowedBundlePath(m.Path, m.Kind) || (m.Path == "bin/chorus-review") != (m.Kind == "binary") {
			return fmt.Errorf("invalid member classification %q", m.Path)
		}
		index[m.Path], prior = m, m.Path
	}
	if index["bin/chorus-review"].Kind != "binary" || index["LICENSE"].Kind != "license" || index["COPYRIGHTS"].Kind != "license" {
		return errors.New("required bundle member missing")
	}
	if v.InstalledAssets.ManagedFixture.BehaviorIdentity != ManagedFixtureBehaviorV1 {
		return errors.New("invalid managed fixture behavior identity")
	}
	assigned := map[string]string{}
	groups := []struct {
		name    string
		members []string
		valid   func(Member) bool
	}{
		{name: "user_configuration_seed", members: v.InstalledAssets.UserConfigurationSeed.Members, valid: validSeedMember},
		{name: "managed_fixture", members: v.InstalledAssets.ManagedFixture.Members, valid: validManagedMember},
		{name: "runner_contracts", members: v.InstalledAssets.RunnerContracts.Members, valid: validRunnerMember},
	}
	for _, group := range groups {
		if len(group.members) == 0 {
			return fmt.Errorf("installed asset group %s is empty", group.name)
		}
		prior := ""
		for _, name := range group.members {
			member, ok := index[name]
			if !ok || CanonicalPath(name) != nil || !strings.HasPrefix(name, "share/chorus-review/") || prior >= name || assigned[name] != "" || !group.valid(member) {
				return fmt.Errorf("invalid %s member %q", group.name, name)
			}
			assigned[name], prior = group.name, name
		}
	}
	for name := range index {
		if strings.HasPrefix(name, "share/chorus-review/") && assigned[name] == "" {
			return fmt.Errorf("bundle member has no installed asset group: %q", name)
		}
		if !strings.HasPrefix(name, "share/chorus-review/") && assigned[name] != "" {
			return fmt.Errorf("non-share member has installed asset group: %q", name)
		}
	}
	return nil
}

func validSeedMember(member Member) bool {
	const configPrefix = "share/chorus-review/config/user-config-seed/"
	const promptPrefix = "share/chorus-review/prompts/user-config-seed/"
	if strings.HasPrefix(member.Path, promptPrefix) {
		return member.Kind == "prompt" && strings.HasSuffix(member.Path, ".md")
	}
	name, ok := strings.CutPrefix(member.Path, configPrefix)
	if !ok {
		return false
	}
	want := map[string]string{"config-template.yaml": "support", "profiles.yaml": "catalog", "focuses.yaml": "catalog", "prompts.yaml": "catalog", "target-catalog.yaml": "catalog"}
	return member.Kind == want[name]
}

func validManagedMember(member Member) bool {
	const configPrefix = "share/chorus-review/config/managed-fixture/"
	const promptPrefix = "share/chorus-review/prompts/managed-fixture/"
	const fixturePrefix = "share/chorus-review/fixtures/managed-fixture-behavior-v1/"
	if strings.HasPrefix(member.Path, promptPrefix) {
		return member.Kind == "prompt" && strings.HasSuffix(member.Path, ".md")
	}
	if strings.HasPrefix(member.Path, fixturePrefix) {
		return member.Kind == "support" && strings.HasSuffix(member.Path, ".json")
	}
	name, ok := strings.CutPrefix(member.Path, configPrefix)
	if !ok {
		return false
	}
	want := map[string]bool{"profiles.yaml": true, "focuses.yaml": true, "prompts.yaml": true, "target-catalog.yaml": true}
	return member.Kind == "catalog" && want[name]
}

func validRunnerMember(member Member) bool {
	if member.Path == "share/chorus-review/examples/source-map.yaml" || strings.HasPrefix(member.Path, "share/chorus-review/config/user-config-seed/") || strings.HasPrefix(member.Path, "share/chorus-review/config/managed-fixture/") || strings.HasPrefix(member.Path, "share/chorus-review/prompts/user-config-seed/") || strings.HasPrefix(member.Path, "share/chorus-review/prompts/managed-fixture/") || strings.HasPrefix(member.Path, "share/chorus-review/fixtures/managed-fixture-behavior-v1/") {
		return false
	}
	return map[string]bool{"schema": true, "policy": true, "adapter": true, "extension": true, "example": true, "support": true}[member.Kind]
}

func DecodeLayout(data []byte) (LayoutV1, error) {
	var v LayoutV1
	err := validateLayoutStructure(data)
	if err == nil {
		err = decodeStrict(data, &v)
	}
	if err == nil {
		err = v.Validate()
	}
	return v, err
}
func DecodeManifest(data []byte) (ManifestV2, error) {
	v, err := decodeManifest(data)
	if err == nil {
		err = validateManifestInventory(v)
	}
	return v, err
}

// DecodePinnedManifest checks the exact bytes of an already admitted manifest.
// Fresh bundle admission uses DecodeManifest and this build's layout instead.
func DecodePinnedManifest(data []byte, expectedSHA256 string) (ManifestV2, error) {
	sum := sha256.Sum256(data)
	if !validDigest(expectedSHA256) || fmt.Sprintf("%x", sum) != expectedSHA256 {
		return ManifestV2{}, errors.New("captured bundle manifest digest mismatch")
	}
	return decodeManifest(data)
}

func decodeManifest(data []byte) (ManifestV2, error) {
	var v ManifestV2
	err := validateManifestStructure(data)
	if err == nil {
		err = decodeStrict(data, &v)
	}
	if err == nil {
		err = v.Validate()
	}
	return v, err
}

func validateManifestInventory(manifest ManifestV2) error {
	layoutBytes := productconfig.BundleLayoutV1()
	layout, err := DecodeLayout(layoutBytes)
	if err != nil {
		return fmt.Errorf("embedded bundle layout: %w", err)
	}
	layoutDigest := sha256.Sum256(layoutBytes)
	if manifest.SourceLayoutSHA256 != fmt.Sprintf("%x", layoutDigest) || len(manifest.Members) != len(layout.Members)+1 {
		return errors.New("manifest does not match the exact bundle layout")
	}
	manifestIndex := make(map[string]Member, len(manifest.Members))
	for _, member := range manifest.Members {
		manifestIndex[member.Path] = member
	}
	for _, expected := range layout.Members {
		member, ok := manifestIndex[expected.BundlePath]
		if !ok || member.Kind != expected.Kind || member.ByteLength != expected.SourceByteLength || member.Mode != expected.Mode || member.SHA256 != expected.SourceSHA256 {
			return fmt.Errorf("manifest member does not match the exact bundle layout: %s", expected.BundlePath)
		}
	}
	return nil
}

func validateLayoutStructure(data []byte) error {
	root, err := exactObject(data, []string{"schema", "layout_version", "members"}, nil)
	if err != nil {
		return err
	}
	members, err := rawArray(root["members"])
	if err != nil {
		return fmt.Errorf("layout members: %w", err)
	}
	for index, member := range members {
		if _, err := exactObject(member, []string{"source_path", "source_byte_length", "source_sha256", "bundle_path", "kind", "mode"}, nil); err != nil {
			return fmt.Errorf("layout member %d: %w", index, err)
		}
	}
	return nil
}

func validateManifestStructure(data []byte) error {
	root, err := exactObject(data, []string{"schema", "layout_version", "release", "source_layout_sha256", "installed_assets", "members"}, nil)
	if err != nil {
		return err
	}
	if _, err := exactObject(root["release"], []string{"version", "commit", "operating_system", "architecture", "development"}, []string{"modified"}); err != nil {
		return fmt.Errorf("release: %w", err)
	}
	assets, err := exactObject(root["installed_assets"], []string{"user_configuration_seed", "managed_fixture", "runner_contracts"}, nil)
	if err != nil {
		return fmt.Errorf("installed_assets: %w", err)
	}
	for _, name := range []string{"user_configuration_seed", "runner_contracts"} {
		group, err := exactObject(assets[name], []string{"members"}, nil)
		if err != nil {
			return fmt.Errorf("installed_assets.%s: %w", name, err)
		}
		if _, err := rawArray(group["members"]); err != nil {
			return fmt.Errorf("installed_assets.%s.members: %w", name, err)
		}
	}
	managed, err := exactObject(assets["managed_fixture"], []string{"behavior_identity", "members"}, nil)
	if err != nil {
		return fmt.Errorf("installed_assets.managed_fixture: %w", err)
	}
	if _, err := rawArray(managed["members"]); err != nil {
		return fmt.Errorf("installed_assets.managed_fixture.members: %w", err)
	}
	members, err := rawArray(root["members"])
	if err != nil {
		return fmt.Errorf("members: %w", err)
	}
	for index, member := range members {
		if _, err := exactObject(member, []string{"path", "kind", "byte_length", "mode", "sha256"}, nil); err != nil {
			return fmt.Errorf("member %d: %w", index, err)
		}
	}
	return nil
}

func exactObject(data []byte, required, optional []string) (map[string]json.RawMessage, error) {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return nil, errors.New("object is null")
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil {
		return nil, err
	}
	if object == nil {
		return nil, errors.New("value is not an object")
	}
	allowed := make(map[string]bool, len(required)+len(optional))
	for _, name := range append(append([]string{}, required...), optional...) {
		allowed[name] = true
	}
	for _, name := range required {
		value, ok := object[name]
		if !ok {
			return nil, fmt.Errorf("required field %q is missing", name)
		}
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return nil, fmt.Errorf("required field %q is null", name)
		}
	}
	for name, value := range object {
		if !allowed[name] {
			return nil, fmt.Errorf("unknown field %q", name)
		}
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return nil, fmt.Errorf("field %q is null", name)
		}
	}
	return object, nil
}

func rawArray(data []byte) ([]json.RawMessage, error) {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return nil, errors.New("array is null")
	}
	var values []json.RawMessage
	if err := json.Unmarshal(data, &values); err != nil {
		return nil, err
	}
	if values == nil {
		return nil, errors.New("value is not an array")
	}
	return values, nil
}
func decodeStrict(data []byte, out any) error {
	if err := rejectDuplicateKeys(data); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		return err
	}
	if err := d.Decode(new(any)); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("trailing JSON value")
		}
		return err
	}
	return nil
}
func rejectDuplicateKeys(data []byte) error {
	if !json.Valid(data) {
		return errors.New("invalid JSON")
	}
	var value any
	return yaml.Unmarshal(data, &value)
}

func allowedBundlePath(p, kind string) bool {
	if p == "bin/chorus-review" {
		return kind == "binary"
	}
	if p == "LICENSE" || p == "COPYRIGHTS" {
		return kind == "license"
	}
	if p == "README.md" || p == "docs/agent-operating-instructions.md" {
		return kind == "support"
	}
	return strings.HasPrefix(p, "share/chorus-review/") && kind != "binary" && kind != "license"
}

var layoutKinds = map[string]bool{"license": true, "catalog": true, "prompt": true, "schema": true, "policy": true, "example": true, "adapter": true, "extension": true, "support": true}
var memberKinds = map[string]bool{"binary": true, "license": true, "catalog": true, "prompt": true, "schema": true, "policy": true, "example": true, "adapter": true, "extension": true, "support": true}
