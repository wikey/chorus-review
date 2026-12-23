package configassets

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Independently measured source-schema pins, including approved amendments.
// Layout output does not supply this path/digest oracle.
func TestCompositionPhysicalSchemaInventory(t *testing.T) {
	root := productRoot(t)
	expected := map[string]string{
		"schemas/configuration-resolution-v8.schema.json":                            "91490c70040ac7de0db9a73b3a77982dfdc5752e3584fe83e5923d53187b9d5c",
		"schemas/counsel-wave-v1.schema.json":                                        "50ab0bc3e4c7865f31bd19ca8a1b778004feba61c0051592af80f6167d820de4",
		"schemas/executor-request-v8.schema.json":                                    "e3c391de01466486d1c0080e11d4217d65637a7b33fa75169a9064f842704a9a",
		"schemas/focus-catalog-v2.schema.json":                                       "6fa6fd591e20d945657da2e0293145e3c87f7bc93d375525606b7ae8a208be0d",
		"schemas/forward-interaction-brief-v1.schema.json":                           "6a78d6382858e5f13280d6bcce9ca3f2f1cf78419743df4a14b35acbe42711f0",
		"schemas/framed-option-candidates-v2.schema.json":                            "3431b20948a494f61cc7f51c1f9c0b16e011e07bfa9dad8396cc6717683da3de",
		"schemas/framed-option-evaluations-v2.schema.json":                           "f63d70301b2033987f9bbadd839d4c529a89e6104f45889bb3f7b2e7b43f7744",
		"schemas/framing-input-response-v2.schema.json":                              "79998e7c722b1294c3c7e1b9043c3599bc078013160cb97a9ea7048d3395515b",
		"schemas/framing-input-v2.schema.json":                                       "294f4e16d915a3520e479747440b957f9b4d9d8b0734f7da7a77bd29168b9a2a",
		"schemas/framing-output-v2.schema.json":                                      "81c794e9b73bb446b9ab8c65db604f22b734885764d62bf02c28362171e62887",
		"schemas/framing-questions-brief-v1.schema.json":                             "1d59cbf40bc7a59e2f0f2a73931ca578d32e7e1cc7d20c8be5b0e829e2f80c7e",
		"schemas/generation/framed-option-candidates-assigned-v2.shared.schema.json": "6a84f769b74a9fd8fdf89c9396a4dfa2cb90ffc84af63ef5fbaf49d92d37d072",
		"schemas/generation/framed-option-candidates-general-v2.shared.schema.json":  "d310ba8a4d5556bb1986e342e844433f3c14c366b76d3e03342882c28c57eb30",
		"schemas/generation/framed-option-evaluations-v2.shared.schema.json":         "a75037062a9802002ba8d1ce5c7d2ca392b227157a8ddbcb00cbdb0fd0aec48b",
		"schemas/generation/raw-finding-ballot-response-v2.shared.schema.json":       "180f95f8cec84fe19ea06abc850ce9523de60f476989446b30f10a953c6af3dd",
		"schemas/implementation-brief-v3.schema.json":                                "a0beb1e95ad0b157858cfcd78e25a5bfeafd2e13572015461ee9da7e677f10bf",
		"schemas/implementation-report-brief-v2.schema.json":                         "0cbb36a494ca585cea725bf9ab22edacd97bfc29e50d1ad5cde97f4f8dcd8e7a",
		"schemas/implementation-report-outcome-v2.schema.json":                       "07e1ed5467d7071d39aaa539a8908888a4f0af36fedab205bf641bbb4e955ced",
		"schemas/implementation-report-response-v2.schema.json":                      "c421c3d7497bed7e0395f4e03b7ac9777b649ae5e1c44d0a9128d36c4cdeae2b",
		"schemas/implementation-report-v2.schema.json":                               "8d734bf00d12e16f95bd3c78b043451041eb58abeddcfa8d8a69483d1c8259e5",
		"schemas/interaction-outcome-v2.schema.json":                                 "9f4c3a3535d3f0dc5195d8b8189f2a9c33532351b0f4d9a1f03f43345e748030",
		"schemas/model-call-context-binding-v3.schema.json":                          "3372d8e2f38b1c97d273dce41941461343ba00a89669144cabbdcf713d4175d7",
		"schemas/option-choice-brief-v3.schema.json":                                 "cbf8d1edafc878abedc9c57329ec717f5261386ea20b0424cb72bd0327b4d724",
		"schemas/option-choice-outcome-v3.schema.json":                               "920d4ab84ec6b8342b355015447ffa4312378535f4868cff57dda7e92e7ddcf1",
		"schemas/option-choice-response-v3.schema.json":                              "8a4515fd7b3e28cbf951c27698b657d717ba6c559d3c49d3e6547d8b9c6cc5de",
		"schemas/options-evaluation-result-v2.schema.json":                           "8171cb89ad3c9f1cc7bed2bcd2f79cf02558148a2cdf3673eb524f91cfbb2451",
		"schemas/options-evaluation-wave-v2.schema.json":                             "e756c77d14256e945a6df7e198a6247f63402bbcf3e474356bffbec2a83c1471",
		"schemas/options-frame-v2.schema.json":                                       "10c46ba50f6de71105418b23d355aa48620d653f53b936c220c8f97b2c68a285",
		"schemas/options-generation-result-v2.schema.json":                           "fe4f0a285ce212504868de9e3a5bb08a910256880ef3c821b12335c764ee4645",
		"schemas/options-generation-wave-v2.schema.json":                             "10b2530e1741d6d7a5254b7d4fb503deaf33391ab3c7b9009a5042dc90776529",
		"schemas/profile-catalog-v3.schema.json":                                     "e13b828207d9d8c2a8d261ef9432312970f6f93d04479bd294ad7d482f3fa5dc",
		"schemas/prompt-catalog-v2.schema.json":                                      "1ccc0321f76fc3de908843c38c8206c3a4ce676e9f3f7057f4a7c73e94edc69f",
		"schemas/raw-ballot-wave-v2.schema.json":                                     "cf53d21103a93660a71270d10c23a81c0604d1e7b382b1f80a53876ba8bfe1d8",
		"schemas/raw-finding-ballot-response-v2.schema.json":                         "5393a5418cb824eb38ae733783fc89db2ba9275c24b5284fe97a5f2f6d343d1b",
		"schemas/raw-finding-ballot-v2.schema.json":                                  "acda7b245f26d416ac7daf7e2be951524c202157c40863fb8d1694c2a1be44b4",
		"schemas/review-context-v1.schema.json":                                      "59113e0b5e385a7254458d3bc0acbece4aa2aba427a3f1e944f66193b8d21a77",
		"schemas/listen-result-v2.schema.json":                                       "132a7465a5ef6c918be20758d949e996faa5a6d2c1b2ce82b57b673f237b79dc",
	}
	expected["schemas/problem-portfolio-v1.schema.json"] = "e937b816a922b65c31a4fe0d92d4f657e569dd38a02fb52212af155f7ff123cf"
	expected["schemas/problem-options-input-v1.schema.json"] = "c3e6e04c69376f54fe55a63bd8a297d6bcd289055aba09f61ea1111e8938083a"
	expected["schemas/problem-portfolio-response-v1.schema.json"] = "7a7edf799d62964e28e4e6ef22614fc3a0c504fa84019e137cb8db80bb0a89cf"
	expected["schemas/problem-options-input-response-v1.schema.json"] = "3c89e3a1ca58458b085b02a46f12d3eb4f93c2e851727b1317fad7f3a2def35c"
	expected["schemas/semantic-framing-questions-v1.schema.json"] = "d9754cd5f78caeed12294595a65f1051f7374370e8388e8b2128cc83160939f4"
	expected["schemas/generation/semantic-framing-questions-v1.shared.schema.json"] = "b5c1360b1ceb2517260d3062b42c0a5d7bf9d8c9a06359b460ed3e501f76ee3a"
	expected["schemas/framing-text-answers-v1.schema.json"] = "d10b184cc825e554aa654b61a9b3d0d663d9c48e155a58dd74b5fdc1229c7366"
	// Spec049: captured zero omits both Questions prompt consumers; positive policy requires both.
	expected["schemas/profile-catalog-v4.schema.json"] = "1e66eb60e247fa7dfe13238c589a95a615d3fab7979f7decc72c1f6c83116b98"
	expected["schemas/problem-counsel-v1.schema.json"] = "9a4b7393360c35867b2f0d55bf57996f06108e8e76457ef3b329351da04fcbba"
	expected["schemas/generation/problem-counsel-v1.shared.schema.json"] = "bc12cda131367d00cf81471245601c2e4b07454876067204a1754996857808b4"
	// Spec055: the replacement Counsel contract ships beside the retired v1
	// pair until the v1 family leaves the embedded schema set.
	expected["schemas/problem-counsel-v2.schema.json"] = "1ce73ec220c25005432f22346a980afe1c85f079ceb324b816f1d0d86fb3ec4c"
	expected["schemas/generation/problem-counsel-v2.shared.schema.json"] = "e86fbbea27b85e19901e829461e0b15eedbeda14e26c8f1502524b1fb0da9246"
	expected["schemas/review-control-facts-v3.schema.json"] = "292353cbb3a538d5ee8e9a06e281dee039a4e10efcd8389a375641e1463e08f7"
	expected["schemas/review-control-response-v2.schema.json"] = "ca3545e384ec68f90221be78f9163635a3318b9fa15fe21c2cff51856a910c6c"
	// Spec057: scoped recovery and onward facts extend the existing outer union.
	expected["schemas/interaction-brief-v2.schema.json"] = "3ed9aad8c720d3ae3871717aeea9b593eccaa8223d849d368e1b515cc2c60931"
	expected["schemas/assignment-recovery-facts-v2.schema.json"] = "ec0c988e415feaa67fe77d6dc69a48ea8c3c0a4b08c03618b022ebcadb8c3834"
	expected["schemas/assignment-recovery-response-v2.schema.json"] = "5cc7640fc31e0fc85d6b6c6e5db90eeb2131e1a88fd32a033052ca68faee2fb1"
	expected["schemas/onward-overlap-facts-v1.schema.json"] = "181118174b38b8b6c5fbfa9d40560f78fbf254d6e4e03cda4266364af7f59039"
	expected["schemas/onward-overlap-facts-v2.schema.json"] = "027307a5bdd16fee646645d55d9754f86a31ac58055697cfc78460741dd9110f"
	expected["schemas/onward-overlap-response-v1.schema.json"] = "85ab1b60969f73f8785d711726aa20b00a223b968d6a988507129e6623048be3"
	expected["schemas/command-result-v2.schema.json"] = "69356f5c95f6137334627a76f49a222c153b08442fa8953c6518cb49a57bc7a4"
	expected["schemas/cue-response-v2.schema.json"] = "5f682f2c414b0fb4e297310dc76ff362cb5f15cc624a93e8947dfcf28ed60d23"
	expected["schemas/inference-process-v2.schema.json"] = "234ac507675e505f11bafaa3a5a613913f4f6e818d203e24389576026cd46b1f"
	expected["schemas/implementation-brief-v4.schema.json"] = "da7e4b928b6b9d3f9977c3425de8978c7c58be94375ddd52a00302a421ae01e6"
	expected["schemas/option-choice-outcome-v4.schema.json"] = "e749e413415dd47f50eb05c40aee23887ad6551cb00376433db3d9f4f4bff9d3"
	expected["schemas/problem-options-input-response-v2.schema.json"] = "13302d5067a99088febe38f831706afa8c790d211acc458b55c8ffc1ff932c35"
	if len(expected) != 63 {
		t.Fatal("schema inventory count changed")
	}
	data, err := os.ReadFile(filepath.Join(root, "config/bundle-layout-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var layout struct {
		Members []struct {
			SourcePath       string `json:"source_path"`
			SourceByteLength int    `json:"source_byte_length"`
			SourceSHA256     string `json:"source_sha256"`
			BundlePath       string `json:"bundle_path"`
			Kind             string `json:"kind"`
			Mode             string `json:"mode"`
		} `json:"members"`
	}
	if err = json.Unmarshal(data, &layout); err != nil {
		t.Fatal(err)
	}
	if len(layout.Members) != 235 {
		t.Fatalf("physical member count %d, want 235", len(layout.Members))
	}
	seen := map[string]bool{}
	paths := map[string]bool{}
	for _, m := range layout.Members {
		if paths[m.BundlePath] {
			t.Fatalf("duplicate physical path %s", m.BundlePath)
		}
		paths[m.BundlePath] = true
		if !strings.HasPrefix(m.SourcePath, "schemas/") {
			continue
		}
		if want, needed := expected[m.SourcePath]; needed {
			if seen[m.SourcePath] {
				t.Fatalf("duplicate schema %s", m.SourcePath)
			}
			seen[m.SourcePath] = true
			raw, e := os.ReadFile(filepath.Join(root, m.SourcePath))
			if e != nil {
				t.Fatal(e)
			}
			hash := fmt.Sprintf("%x", sha256.Sum256(raw))
			if hash != want || m.SourceSHA256 != want || m.SourceByteLength != len(raw) || m.BundlePath != "share/chorus-review/"+m.SourcePath || m.Kind != "schema" || m.Mode != "0644" {
				t.Fatalf("schema %s differs from independent physical inventory", m.SourcePath)
			}
			if len(m.BundlePath) > 100 {
				t.Fatalf("schema bundle path exceeds 100 bytes: %s", m.BundlePath)
			}
		}
	}
	if len(seen) != len(expected) {
		t.Fatalf("listed newly required + changed schemas %d, want %d", len(seen), len(expected))
	}
	for _, alias := range []string{"schemas/archive-command-result-v1.schema.json", "schemas/archive-manifest-v2.schema.json", "schemas/command-result-v1.schema.json", "schemas/listen-result-v1.schema.json"} {
		for _, m := range layout.Members {
			if m.SourcePath == alias {
				t.Fatalf("historical unneeded schema promoted: %s", alias)
			}
		}
	}
}
