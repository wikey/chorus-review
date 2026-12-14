package bundle

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	productconfig "github.com/wikey/chorus-review/config"
	"github.com/wikey/chorus-review/internal/buildinfo"
)

const digestA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func validLayout() LayoutV1 {
	return LayoutV1{Schema: LayoutSchemaV1, LayoutVersion: 1, Members: []LayoutMember{{SourcePath: "LICENSE", SourceByteLength: 1, SourceSHA256: digestA, BundlePath: "LICENSE", Kind: "license", Mode: "0644"}}}
}

func validManifest() ManifestV2 {
	layoutBytes := productconfig.BundleLayoutV1()
	layout, err := DecodeLayout(layoutBytes)
	if err != nil {
		panic(err)
	}
	members := []Member{{Path: "bin/chorus-review", Kind: "binary", ByteLength: 1, Mode: "0755", SHA256: digestA}}
	for _, item := range layout.Members {
		members = append(members, Member{Path: item.BundlePath, Kind: item.Kind, ByteLength: item.SourceByteLength, Mode: item.Mode, SHA256: item.SourceSHA256})
	}
	SortMembers(members)
	assets := InstalledAssetsV2{ManagedFixture: ManagedFixtureGroup{BehaviorIdentity: ManagedFixtureBehaviorV1}}
	for _, member := range members {
		switch {
		case validSeedMember(member):
			assets.UserConfigurationSeed.Members = append(assets.UserConfigurationSeed.Members, member.Path)
		case validManagedMember(member):
			assets.ManagedFixture.Members = append(assets.ManagedFixture.Members, member.Path)
		case strings.HasPrefix(member.Path, "share/chorus-review/") && validRunnerMember(member):
			assets.RunnerContracts.Members = append(assets.RunnerContracts.Members, member.Path)
		}
	}
	layoutDigest := sha256.Sum256(layoutBytes)
	return ManifestV2{Schema: ManifestSchemaV2, LayoutVersion: 1, Release: buildinfo.Identity{Version: "v1", Commit: "0123456789abcdef0123456789abcdef01234567", OperatingSystem: "linux", Architecture: "amd64"}, SourceLayoutSHA256: fmt.Sprintf("%x", layoutDigest), InstalledAssets: assets, Members: members}
}

func TestStrictLayoutAndManifestValidation(t *testing.T) {
	lb, _ := json.Marshal(validLayout())
	if _, err := DecodeLayout(lb); err != nil {
		t.Fatal(err)
	}
	mb, _ := json.Marshal(validManifest())
	if _, err := DecodeManifest(mb); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"unknown":   append(lb[:len(lb)-1], []byte(`,"x":1}`)...),
		"trailing":  append(lb, []byte(`{}`)...),
		"duplicate": []byte(`{"schema":"chorus-review.bundle-layout.v1","schema":"chorus-review.bundle-layout.v1","layout_version":1,"members":[]}`),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeLayout(data); err == nil {
				t.Fatal("invalid layout accepted")
			}
		})
	}
	for _, path := range []string{"", "/abs", "../x", "a/../b", `a\\b`, "a//b", ".", "a/./b"} {
		if CanonicalPath(path) == nil {
			t.Fatalf("invalid path accepted: %q", path)
		}
	}
	bad := validLayout()
	bad.Members = append(bad.Members, bad.Members[0])
	if err := bad.Validate(); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate layout result: %v", err)
	}
}

func TestManifestV2StrictPresenceAndGroupClosure(t *testing.T) {
	validBytes, err := json.Marshal(validManifest())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeManifest(validBytes); err != nil {
		t.Fatal(err)
	}

	var valid map[string]any
	if err := json.Unmarshal(validBytes, &valid); err != nil {
		t.Fatal(err)
	}
	mutations := map[string]func(map[string]any){
		"manifest v1":  func(value map[string]any) { value["schema"] = "chorus-review.bundle-manifest.v1" },
		"missing root": func(value map[string]any) { delete(value, "installed_assets") },
		"null root":    func(value map[string]any) { value["installed_assets"] = nil },
		"unknown nested": func(value map[string]any) {
			value["installed_assets"].(map[string]any)["unknown"] = true
		},
		"empty group": func(value map[string]any) {
			value["installed_assets"].(map[string]any)["user_configuration_seed"].(map[string]any)["members"] = []any{}
		},
		"null member array": func(value map[string]any) {
			value["installed_assets"].(map[string]any)["runner_contracts"].(map[string]any)["members"] = nil
		},
		"unresolved group member": func(value map[string]any) {
			value["installed_assets"].(map[string]any)["runner_contracts"].(map[string]any)["members"] = []any{"share/chorus-review/schemas/absent.json"}
		},
		"dual custody": func(value map[string]any) {
			assets := value["installed_assets"].(map[string]any)
			runner := assets["runner_contracts"].(map[string]any)["members"].([]any)
			assets["runner_contracts"].(map[string]any)["members"] = append(runner, "share/chorus-review/config/user-config-seed/profiles.yaml")
		},
		"incomplete custody": func(value map[string]any) {
			assets := value["installed_assets"].(map[string]any)
			assets["managed_fixture"].(map[string]any)["members"] = []any{"share/chorus-review/config/user-config-seed/profiles.yaml"}
		},
		"license grouped": func(value map[string]any) {
			group := value["installed_assets"].(map[string]any)["runner_contracts"].(map[string]any)
			group["members"] = append(group["members"].([]any), "LICENSE")
		},
		"wrong behavior": func(value map[string]any) {
			value["installed_assets"].(map[string]any)["managed_fixture"].(map[string]any)["behavior_identity"] = "other"
		},
		"self-consistent truncation": func(value map[string]any) {
			assets := value["installed_assets"].(map[string]any)
			group := assets["runner_contracts"].(map[string]any)
			runner := group["members"].([]any)
			removed := runner[len(runner)-1].(string)
			group["members"] = runner[:len(runner)-1]
			members := value["members"].([]any)
			for index, member := range members {
				if member.(map[string]any)["path"] == removed {
					value["members"] = append(members[:index], members[index+1:]...)
					break
				}
			}
		},
		"duplicate path with differing fields": func(value map[string]any) {
			members := value["members"].([]any)
			duplicate := cloneJSONMap(t, members[len(members)-1].(map[string]any))
			duplicate["byte_length"] = duplicate["byte_length"].(float64) + 1
			value["members"] = append(members, duplicate)
		},
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			candidate := cloneJSONMap(t, valid)
			mutate(candidate)
			data, err := json.Marshal(candidate)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := DecodeManifest(data); err == nil {
				t.Fatal("invalid manifest accepted")
			}
		})
	}

	for name, data := range map[string][]byte{
		"missing development": []byte(strings.Replace(string(validBytes), `,"development":false`, "", 1)),
		"duplicate nested":    []byte(strings.Replace(string(validBytes), `"runner_contracts":{"members":`, `"runner_contracts":{"members":[],"members":`, 1)),
		"trailing value":      append(append([]byte{}, validBytes...), []byte(`{}`)...),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeManifest(data); err == nil {
				t.Fatal("structurally invalid manifest accepted")
			}
		})
	}
}

func cloneJSONMap(t *testing.T, value map[string]any) map[string]any {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var clone map[string]any
	if err := json.Unmarshal(data, &clone); err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(clone, nil) {
		t.Fatal("nil JSON clone")
	}
	return clone
}
