package bundle

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/configassets"
	"github.com/wikey/chorus-review/internal/fsrename"
)

type StageRequest struct {
	SourceRoot, LayoutPath, BinaryPath, OutputRoot string
	Release                                        buildinfo.Identity
}
type StageResult struct {
	Outcome        string `json:"outcome"`
	OutputRoot     string `json:"output_root"`
	ManifestPath   string `json:"manifest_path"`
	ManifestSHA256 string `json:"manifest_sha256"`
	MemberCount    int    `json:"member_count"`
	TotalBytes     int64  `json:"total_bytes"`
}

// ErrStageVisible means the complete, verified bundle is visible, but the
// parent sync did not succeed. The destination remains an incumbent.
var ErrStageVisible = errors.New("bundle is visible but synchronization was not acknowledged")

func Stage(r StageRequest) (StageResult, error) { return stage(r, nil) }

func stage(r StageRequest, fault func(string) error) (result StageResult, err error) {
	if !cleanAbsolute(r.SourceRoot) || !cleanAbsolute(r.LayoutPath) || !cleanAbsolute(r.BinaryPath) || !cleanAbsolute(r.OutputRoot) {
		return result, errors.New("bundle stage paths must be clean and absolute")
	}
	if _, e := os.Lstat(r.OutputRoot); !errors.Is(e, os.ErrNotExist) {
		return result, errors.New("bundle output is not absent")
	}
	generated, e := configassets.CheckProductTree(r.SourceRoot)
	if e != nil {
		return result, e
	}
	layoutBytes, e := readRegular(r.LayoutPath)
	if e != nil {
		return result, e
	}
	layout, e := DecodeLayout(layoutBytes)
	if e != nil {
		return result, e
	}
	if e = validateGeneratedLayout(layout, generated); e != nil {
		return result, e
	}
	binary, e := readRegular(r.BinaryPath)
	if e != nil {
		return result, e
	}
	if e = buildinfo.InspectBytes(binary, r.Release); e != nil {
		return result, e
	}
	if forbidden("bin/chorus-review", binary, "binary") {
		return result, errors.New("bundle forbidden content: bin/chorus-review")
	}
	files := map[string][]byte{"bin/chorus-review": binary}
	members := make([]Member, 0, len(layout.Members)+1)
	sum := sha256.Sum256(binary)
	members = append(members, Member{Path: "bin/chorus-review", Kind: "binary", ByteLength: int64(len(binary)), Mode: "0755", SHA256: fmt.Sprintf("%x", sum)})
	for _, m := range layout.Members {
		data, e := readSource(r.SourceRoot, m.SourcePath)
		if e != nil {
			return result, e
		}
		sum := sha256.Sum256(data)
		if int64(len(data)) != m.SourceByteLength || fmt.Sprintf("%x", sum) != m.SourceSHA256 {
			return result, fmt.Errorf("bundle source mismatch: %s", m.SourcePath)
		}
		if forbidden(m.SourcePath, data, m.Kind) || forbidden(m.BundlePath, data, m.Kind) {
			return result, fmt.Errorf("bundle forbidden content: %s", m.BundlePath)
		}
		files[m.BundlePath] = data
		members = append(members, Member{Path: m.BundlePath, Kind: m.Kind, ByteLength: int64(len(data)), Mode: m.Mode, SHA256: m.SourceSHA256})
	}
	SortMembers(members)
	assets, e := installedAssets(members, generated)
	if e != nil {
		return result, e
	}
	layoutSum := sha256.Sum256(layoutBytes)
	manifest := ManifestV2{Schema: ManifestSchemaV2, LayoutVersion: 1, Release: r.Release, SourceLayoutSHA256: fmt.Sprintf("%x", layoutSum), InstalledAssets: assets, Members: members}
	if e = manifest.Validate(); e != nil {
		return result, e
	}
	if e = validateManifestInventory(manifest); e != nil {
		return result, e
	}
	parent := filepath.Dir(r.OutputRoot)
	dir, e := fsrename.OpenParent(parent)
	if e != nil {
		return result, e
	}
	defer dir.Close()
	candidate, e := os.MkdirTemp(parent, "."+filepath.Base(r.OutputRoot)+".tmp-")
	if e != nil {
		return result, e
	}
	defer func() {
		if candidate != "" {
			_ = os.RemoveAll(candidate)
		}
	}()
	if e = os.Chmod(candidate, 0755); e != nil {
		return result, e
	}
	for _, m := range members {
		if e = writeFile(candidate, m.Path, files[m.Path], m.Mode); e != nil {
			return result, e
		}
		result.TotalBytes += m.ByteLength
	}
	manifestBytes, _ := json.MarshalIndent(manifest, "", "  ")
	manifestBytes = append(manifestBytes, '\n')
	if e = writeFile(candidate, "bundle-manifest.json", manifestBytes, "0644"); e != nil {
		return result, e
	}
	if _, e = VerifyRoot(candidate); e != nil {
		return result, e
	}
	if e = syncTreeDirs(candidate); e != nil {
		return result, e
	}
	if fault != nil {
		if e = fault("publish"); e != nil {
			return result, e
		}
	}
	if e = fsrename.NoReplace(candidate, r.OutputRoot); e != nil {
		return result, e
	}
	candidate = ""
	if fault != nil {
		e = fault("dir_sync")
	}
	if e == nil {
		e = dir.Sync()
	}
	if e != nil {
		return result, errors.Join(ErrStageVisible, e)
	}
	manifestSum := sha256.Sum256(manifestBytes)
	return StageResult{Outcome: "staged", OutputRoot: r.OutputRoot, ManifestPath: filepath.Join(r.OutputRoot, "bundle-manifest.json"), ManifestSHA256: fmt.Sprintf("%x", manifestSum), MemberCount: len(members), TotalBytes: result.TotalBytes}, nil
}

func cleanAbsolute(p string) bool { return filepath.IsAbs(p) && filepath.Clean(p) == p }
func readSource(root, name string) ([]byte, error) {
	info, e := os.Lstat(root)
	if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("invalid bundle source root")
	}
	current := root
	parts := strings.Split(name, "/")
	for _, part := range parts[:len(parts)-1] {
		current = filepath.Join(current, part)
		info, e = os.Lstat(current)
		if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("bundle source ancestor mismatch")
		}
	}
	return readRegular(filepath.Join(current, parts[len(parts)-1]))
}
func readRegular(path string) ([]byte, error) {
	data, info, e := readObserved(path)
	if e != nil || !info.Mode().IsRegular() {
		return nil, errors.New("bundle source is not regular")
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Nlink != 1 {
		return nil, errors.New("bundle source link count is not one")
	}
	return data, nil
}
func writeFile(root, name string, data []byte, mode string) error {
	p := filepath.Join(root, filepath.FromSlash(name))
	if e := os.MkdirAll(filepath.Dir(p), 0755); e != nil {
		return e
	}
	for dir := filepath.Dir(p); dir != root; dir = filepath.Dir(dir) {
		if e := os.Chmod(dir, 0755); e != nil {
			return e
		}
	}
	perm := os.FileMode(0644)
	if mode == "0755" {
		perm = 0755
	}
	f, e := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if e != nil {
		return e
	}
	// The exclusive open above is subject to the process umask, so the
	// declared mode is fixed on the descriptor itself. Chmod before the
	// write keeps the mode change covered by the final sync below.
	if e = f.Chmod(perm); e == nil {
		if _, e = f.Write(data); e == nil {
			e = f.Sync()
		}
	}
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	return e
}
func forbidden(name string, data []byte, kind string) bool {
	lower := strings.ToLower(name)
	closedPath := "/" + strings.Trim(lower, "/") + "/"
	for _, segment := range []string{
		".agents", ".aws", ".azure", ".cache", ".git", ".github", ".idea", ".specify", ".venv", ".vscode", ".worktrees",
		"account", "accounts", "credential", "credentials", "gcloud", "model-catalog", "model-catalogs", "models", "node_modules",
		"reviews", "session", "sessions", "site-packages", "specs", "testdata", "vendor",
	} {
		if strings.Contains(closedPath, "/"+segment+"/") {
			return true
		}
	}
	base := lower
	if slash := strings.LastIndexByte(base, '/'); slash >= 0 {
		base = base[slash+1:]
	}
	for _, exact := range []string{
		".netrc", "access_tokens.db", "account.json", "application_default_credentials.json", "auth.json", "azureprofile.json",
		"credentials", "credentials.db", "credentials.json", "models.json", "models.yaml", "models.yml", "msal_token_cache.json", "session.json",
	} {
		if base == exact {
			return true
		}
	}
	for _, suffix := range []string{".7z", ".bz2", ".class", ".dll", ".dylib", ".exe", ".gz", ".jar", ".rar", ".so", ".tar", ".tgz", ".wasm", ".xz", ".zip"} {
		if strings.HasSuffix(base, suffix) {
			return true
		}
	}
	if bytes.Contains(data, []byte("/home/")) && bytes.Contains(data, []byte("/chorus-review-")) {
		return true
	}
	lowerData := bytes.ToLower(data)
	for _, b := range [][]byte{
		[]byte("/home/ian"), []byte(".worktrees/"), []byte("node_modules/"),
		[]byte("-----begin private key"), []byte("-----begin openssh private key"), []byte("-----begin rsa private key"), []byte("-----begin ec private key"),
	} {
		if bytes.Contains(lowerData, b) {
			return true
		}
	}
	if kind == "binary" {
		return false
	}
	for _, b := range [][]byte{
		[]byte("aws_access_key_id"), []byte("aws_secret_access_key"), []byte("aws_session_token"),
		[]byte(`"access_token"`), []byte(`"refresh_token"`), []byte(`"client_secret"`), []byte(`"private_key"`),
		[]byte("openai_api_key"), []byte("anthropic_api_key"), []byte("openrouter_api_key"), []byte("google_api_key"), []byte("gemini_api_key"),
		[]byte("claude_code_oauth_token"), []byte("authorization: bearer"), []byte("session_token"), []byte("account_id"), []byte("model_catalog"),
	} {
		if bytes.Contains(lowerData, b) {
			return true
		}
	}
	if kind != "prompt" && (bytes.HasPrefix(lowerData, []byte("models:")) || bytes.Contains(lowerData, []byte("\nmodels:")) || bytes.Contains(lowerData, []byte(`"models"`+":"))) {
		return true
	}
	return (bytes.HasPrefix(data, []byte("#!")) && kind != "adapter" && kind != "extension") ||
		(len(data) >= 4 && (bytes.Equal(data[:4], []byte("\x7fELF")) || bytes.Equal(data[:4], []byte("\x00asm")) || bytes.Equal(data[:4], []byte("\xfe\xed\xfa\xce")) || bytes.Equal(data[:4], []byte("\xfe\xed\xfa\xcf")) || bytes.Equal(data[:4], []byte("\xce\xfa\xed\xfe")) || bytes.Equal(data[:4], []byte("\xcf\xfa\xed\xfe")))) ||
		(len(data) >= 2 && (bytes.Equal(data[:2], []byte("MZ")) || bytes.Equal(data[:2], []byte("PK")) || bytes.Equal(data[:2], []byte("\x1f\x8b")) || bytes.Equal(data[:2], []byte("BZ")))) ||
		(len(data) >= 6 && bytes.Equal(data[:6], []byte("7z\xbc\xaf\x27\x1c"))) ||
		(len(data) >= 6 && bytes.Equal(data[:6], []byte("\xfd7zXZ\x00"))) ||
		(len(data) >= 8 && bytes.Equal(data[:8], []byte("!<arch>\n"))) ||
		(len(data) >= 6 && (bytes.Equal(data[:6], []byte("070701")) || bytes.Equal(data[:6], []byte("070702")) || bytes.Equal(data[:6], []byte("070707")))) ||
		(len(data) >= 262 && bytes.Equal(data[257:262], []byte("ustar")))
}
func syncDir(path string) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}
func syncTreeDirs(root string) error {
	var dirs []string
	if e := filepath.WalkDir(root, func(p string, d os.DirEntry, e error) error {
		if e == nil && d.IsDir() {
			dirs = append(dirs, p)
		}
		return e
	}); e != nil {
		return e
	}
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, dir := range dirs {
		if e := syncDir(dir); e != nil {
			return e
		}
	}
	return nil
}

func installedAssets(members []Member, generated configassets.Trees) (InstalledAssetsV2, error) {
	expectedSeed, expectedManaged := expectedGeneratedMembers(generated)
	index := make(map[string]Member, len(members))
	assets := InstalledAssetsV2{ManagedFixture: ManagedFixtureGroup{BehaviorIdentity: ManagedFixtureBehaviorV1}}
	for _, member := range members {
		index[member.Path] = member
		switch {
		case validSeedMember(member):
			assets.UserConfigurationSeed.Members = append(assets.UserConfigurationSeed.Members, member.Path)
		case validManagedMember(member):
			assets.ManagedFixture.Members = append(assets.ManagedFixture.Members, member.Path)
		case strings.HasPrefix(member.Path, "share/chorus-review/") && validRunnerMember(member):
			assets.RunnerContracts.Members = append(assets.RunnerContracts.Members, member.Path)
		case strings.HasPrefix(member.Path, "share/chorus-review/"):
			return InstalledAssetsV2{}, fmt.Errorf("bundle member has no valid custody class: %s", member.Path)
		}
	}
	for name, expected := range expectedSeed {
		if member, ok := index[name]; !ok || member.Kind != expected.kind {
			return InstalledAssetsV2{}, fmt.Errorf("generated seed member missing or reclassified: %s", name)
		}
	}
	for _, name := range assets.UserConfigurationSeed.Members {
		if expectedSeed[name].kind == "" {
			return InstalledAssetsV2{}, fmt.Errorf("extra generated seed member: %s", name)
		}
	}
	for name, expected := range expectedManaged {
		if member, ok := index[name]; !ok || member.Kind != expected.kind {
			return InstalledAssetsV2{}, fmt.Errorf("generated managed member missing or reclassified: %s", name)
		}
	}
	for _, name := range assets.ManagedFixture.Members {
		if expectedManaged[name].kind == "" {
			return InstalledAssetsV2{}, fmt.Errorf("extra generated managed member: %s", name)
		}
	}
	return assets, nil
}

type expectedGeneratedMember struct {
	kind, sourcePath string
}

func expectedGeneratedMembers(generated configassets.Trees) (map[string]expectedGeneratedMember, map[string]expectedGeneratedMember) {
	seed := map[string]expectedGeneratedMember{}
	managed := map[string]expectedGeneratedMember{
		"share/chorus-review/config/managed-fixture/target-catalog.yaml": {kind: "catalog", sourcePath: "packaging/assets/fixture-target-catalog.yaml"},
	}
	for _, file := range generated.Editable {
		if relative, ok := strings.CutPrefix(file.Path, "prompts/"); ok {
			seed["share/chorus-review/prompts/user-config-seed/"+relative] = expectedGeneratedMember{kind: "prompt", sourcePath: "packaging/assets/user-config-seed/" + file.Path}
		} else {
			kind := "catalog"
			if file.Path == "config-template.yaml" {
				kind = "support"
			}
			seed["share/chorus-review/config/user-config-seed/"+file.Path] = expectedGeneratedMember{kind: kind, sourcePath: "packaging/assets/user-config-seed/" + file.Path}
		}
	}
	for _, file := range generated.Managed {
		if relative, ok := strings.CutPrefix(file.Path, "prompts/"); ok {
			managed["share/chorus-review/prompts/managed-fixture/"+relative] = expectedGeneratedMember{kind: "prompt", sourcePath: "packaging/assets/managed-fixture/" + file.Path}
		} else {
			managed["share/chorus-review/config/managed-fixture/"+file.Path] = expectedGeneratedMember{kind: "catalog", sourcePath: "packaging/assets/managed-fixture/" + file.Path}
		}
	}
	for _, stem := range []string{"review-nonempty", "review-no-findings", "grouping-nonempty", "framing-ballot-nonempty", "option-candidates-implicit-nonempty", "option-candidates-framed-general-nonempty", "option-candidates-framed-assigned-nonempty", "option-candidates-implicit-zero", "option-evaluations-nonempty"} {
		for _, suffix := range []string{"request.json", "expected-output.json"} {
			name := stem + "." + suffix
			managed["share/chorus-review/fixtures/managed-fixture-behavior-v1/"+name] = expectedGeneratedMember{kind: "support", sourcePath: "packaging/assets/managed-fixture-behavior-v1/" + name}
		}
	}
	return seed, managed
}

func validateGeneratedLayout(layout LayoutV1, generated configassets.Trees) error {
	seed, managed := expectedGeneratedMembers(generated)
	expected := make(map[string]expectedGeneratedMember, len(seed)+len(managed))
	for path, member := range seed {
		expected[path] = member
	}
	for path, member := range managed {
		expected[path] = member
	}
	seen := map[string]bool{}
	for _, member := range layout.Members {
		want, ok := expected[member.BundlePath]
		if !ok {
			continue
		}
		if member.SourcePath != want.sourcePath || member.Kind != want.kind {
			return fmt.Errorf("generated layout member mismatched: %s", member.BundlePath)
		}
		seen[member.BundlePath] = true
	}
	for path := range expected {
		if !seen[path] {
			return fmt.Errorf("generated layout member missing: %s", path)
		}
	}
	return nil
}

func SortMembers(m []Member) { sort.Slice(m, func(i, j int) bool { return m[i].Path < m[j].Path }) }
