//go:build darwin && arm64 && cgo

package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

const (
	nativeReviewBatchRoot = "/Users/some/Chorus057-T012-batch-11"
	nativeReviewAssetRoot = "/Users/some/Chorus057-T012-assets-01/payload"
	nativeReviewHealth    = "chorus-057-fixture-ready"
)

// The approved PF gate passes the exact already-listening socket. The driver
// never binds a new network endpoint or starts either client outside Seatbelt.
func TestNativeReviewHeldDriver057(t *testing.T) {
	if os.Getenv("CHORUS057_T012_HELD_PORT") == "" {
		t.Skip("no held fixture socket")
	}
	root, client, endpoint, protocol := nativeReviewBatchInputs(t)
	if os.Getenv("CHORUS057_T012_SCOPED") != "" {
		t.Fatal("provider driver cannot enter the scoped product role")
	}
	fd := os.NewFile(3, "held-native-review-endpoint")
	if fd == nil {
		t.Fatal("held endpoint descriptor missing")
	}
	listener, err := net.FileListener(fd)
	fileErr := fd.Close()
	if err != nil || fileErr != nil {
		t.Fatal(errors.Join(err, fileErr))
	}
	defer listener.Close()
	actual, ok := listener.Addr().(*net.TCPAddr)
	if !ok || actual.AddrPort().Addr().Unmap() != endpoint.Addr() || actual.Port != int(endpoint.Port()) {
		t.Fatal("inherited Review fixture endpoint differs from its held lease")
	}
	if err := os.Mkdir(filepath.Join(root, "tmp"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "home"), 0700); err != nil {
		t.Fatal(err)
	}
	provider := &nativeReviewProvider{protocol: protocol, limit: 8}
	mode := os.Getenv("CHORUS057_T012_MODE")
	if mode == "stock-result-faults" {
		provider.resultFault = func() string { return readNativeStockFault(root) }
	}
	var deadlineDone chan bool
	var requestReady chan time.Time
	if mode == "deadline" || mode == "controller-loss" {
		deadlineDone = make(chan bool, provider.limit)
		requestReady = make(chan time.Time, provider.limit)
		provider.holdModel = func(r *http.Request) {
			requestReady <- time.Now()
			deadline := time.NewTimer(10 * time.Second)
			defer deadline.Stop()
			select {
			case <-r.Context().Done():
				deadlineDone <- true
			case <-deadline.C:
				deadlineDone <- false
			}
		}
	}
	server := &http.Server{
		ReadHeaderTimeout: time.Second, ReadTimeout: 3 * time.Second, WriteTimeout: 3 * time.Second, MaxHeaderBytes: 32 << 10,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet && r.URL.Path == "/health" && r.URL.RawQuery == "" {
				_, _ = io.WriteString(w, nativeReviewHealth)
				return
			}
			provider.ServeHTTP(w, r)
		}),
	}
	serverDone := make(chan error, 1)
	go func() { serverDone <- server.Serve(listener) }()
	defer func() {
		_ = server.Close()
		if err := <-serverDone; !errors.Is(err, http.ErrServerClosed) {
			t.Errorf("held provider did not join: %v", err)
		}
	}()
	policy := fmt.Sprintf(`(version 1)
(allow default)
(deny network*)
(allow network-outbound (remote tcp "localhost:%d"))
(deny file-write*)
(allow file-write* (subpath "%s") (literal "/dev/null"))
(deny file-read-data (subpath "/Volumes/My Shared Files"))
(deny file-read-data (require-all
    (subpath "/Users/some")
    (require-not (subpath "%s"))
    (require-not (subpath "%s"))
    (require-not (subpath "%s/driver"))
    (require-not (subpath "%s/bundle"))))
`, endpoint.Port(), root, root, nativeReviewAssetRoot, nativeReviewBatchRoot, nativeReviewBatchRoot)
	policyPath := filepath.Join(root, "review-confined.sb")
	if err := os.WriteFile(policyPath, []byte(policy), 0600); err != nil {
		t.Fatal(err)
	}
	runner, err := os.Executable()
	if err != nil || runner != filepath.Join(nativeReviewBatchRoot, "driver/bin/native-review-fixture.test") {
		t.Fatal("driver identity is not the sealed batch executable")
	}
	alive, stop := signal.NotifyContext(t.Context(), os.Interrupt)
	defer stop()
	cell, cancel := context.WithTimeout(alive, 36*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cell, "/usr/bin/sandbox-exec", "-f", policyPath, runner, "-test.run=^TestNativeReviewScopedProduct057$", "-test.v", "-test.timeout=34s")
	cmd.Dir = root
	cmd.Env = []string{"HOME=" + filepath.Join(root, "home"), "TMPDIR=" + filepath.Join(root, "tmp"), "PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LC_ALL=C",
		"CHORUS057_T012_BATCH=" + nativeReviewBatchRoot, "CHORUS057_T012_CLIENT=" + client, "CHORUS057_T012_MODE=" + mode, "CHORUS057_T012_HELD_PORT=" + strconv.Itoa(int(endpoint.Port())), "CHORUS057_T012_SCOPED=1"}
	if client == "pi" {
		cmd.Env = append(cmd.Env, "OPENAI_API_KEY="+nativeReviewFixtureKey)
	} else {
		cmd.Env = append(cmd.Env, "ANTHROPIC_API_KEY="+nativeReviewFixtureKey)
	}
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = time.Second
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	switch mode {
	case "controller-loss":
		err = runNativeReviewControllerLoss(cell, cmd, root, client, requestReady)
	case "cancel-before-ack":
		err = runNativeReviewCanceledAck(cell, cmd, root)
	default:
		err = cmd.Run()
	}
	fmt.Printf("fixture_http_routing %s\n", &provider.routing)
	if err != nil {
		t.Fatalf("resolved product fixture failed, provider requests=%d model=%d auxiliary=%d refused=%d: %v", provider.requests.Load(), provider.model.Load(), provider.aux.Load(), provider.refused.Load(), err)
	}
	if provider.model.Load() < 1 || provider.refused.Load() != 0 || provider.requests.Load() > provider.limit {
		t.Fatalf("unexpected independent provider counts: total=%d model=%d auxiliary=%d refused=%d", provider.requests.Load(), provider.model.Load(), provider.aux.Load(), provider.refused.Load())
	}
	if mode == "stock-result-faults" {
		missing, malformed := provider.missing.Load(), provider.malformed.Load()
		ownerLoss, retained := provider.ownerLoss.Load(), provider.retained.Load()
		expectedRetained := int64(1)
		if client == "claude" {
			expectedRetained = 2
		}
		if missing != 1 || malformed < 1 || malformed > 2 || ownerLoss != 1 || retained != expectedRetained || provider.model.Load() != missing+malformed+ownerLoss+retained {
			t.Fatalf("fault fixture counts differ: missing=%d malformed=%d owner_loss=%d retained=%d", missing, malformed, ownerLoss, retained)
		}
		fmt.Printf("review_fixture_result_faults=%s missing_turns=%d malformed_turns=%d owner_loss_turns=%d retained_turns=%d\n", client, missing, malformed, ownerLoss, retained)
	}
	if mode == "stock-repeat-drift" && (client == "pi" && provider.model.Load() != 2 || client == "claude" && provider.model.Load() != 4) {
		t.Fatal("repeat/drift stock fixture did not observe exactly the two ordinary request sequences")
	}
	if mode == "cancel-before-ack" && provider.model.Load() != 1 {
		t.Fatal("cancel-before-ack did not retain exactly one local model request")
	}
	if deadlineDone != nil {
		if provider.model.Load() != 1 {
			t.Fatal("deadline cell did not admit exactly one model request")
		}
		select {
		case ended := <-deadlineDone:
			if !ended {
				t.Fatal("model request reached the fixture's outer timer before disconnection")
			}
		case <-time.After(time.Second):
			t.Fatal("held model request did not disconnect within the fixture join bound")
		}
	}
	fmt.Printf("review_fixture_client=%s provider_requests=%d model=%d auxiliary=%d refused=%d policy_sha256=%s\n", client, provider.requests.Load(), provider.model.Load(), provider.aux.Load(), provider.refused.Load(), nativeReviewHex([]byte(policy)))
}

func TestNativeReviewScopedProduct057(t *testing.T) {
	if os.Getenv("CHORUS057_T012_SCOPED") != "1" {
		t.Skip("no scoped product fixture selected")
	}
	root, client, endpoint, protocol := nativeReviewBatchInputs(t)
	// The exact child re-observes both an allowed input and the live outbox
	// denial before using the tested Service seam. No real credentials are
	// present in either the controller or selected client environments.
	share := "/Volumes/My Shared Files/chorus057-outbox/t012-assets-01.txt"
	if f, err := os.Open(share); err == nil {
		_ = f.Close()
		t.Fatal("scoped child can read the shared outbox")
	} else if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("shared outbox deny unestablished: %v", err)
	}
	ctx, stop := signal.NotifyContext(t.Context(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 32*time.Second)
	defer cancel()
	transport := &http.Transport{DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	probe := &http.Client{Transport: transport, Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+endpoint.String()+"/health", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := probe.Do(req)
	if err != nil {
		t.Fatalf("same held endpoint is unavailable in product sandbox: %v", err)
	}
	ready, e := io.ReadAll(io.LimitReader(response.Body, 128))
	_ = response.Body.Close()
	if e != nil || response.StatusCode != 200 || string(ready) != nativeReviewHealth {
		t.Fatal("held product endpoint has the wrong fixture identity")
	}
	if os.Getenv("CHORUS057_T012_MODE") == "stock-result-faults" {
		testNativeStockFixtureSing(t, ctx, root, client, endpoint, protocol)
		return
	}
	manifest := nativeFixtureRead(t, filepath.Join(nativeReviewAssetRoot, "files.sha256"), 3<<20)
	links := nativeFixtureRead(t, filepath.Join(nativeReviewAssetRoot, "links.txt"), 8192)
	assets, err := parseNativeReviewAssetSet(nativeReviewAssetRoot, manifest, links, nativeReviewAssetManifestSHA, nativeReviewAssetLinksSHA, nativeReviewAssetCount, nativeReviewLinkCount)
	if err != nil {
		t.Fatal(err)
	}
	// These prepared fixture pins come from the independently staged launch
	// manifest, never by observing launch inputs and calling them expected.
	var pins struct{ Controller, Shim inference.NativeRecipeFile }
	if err := json.Unmarshal(nativeFixtureRead(t, filepath.Join(nativeReviewBatchRoot, "driver/launch-pins.json"), 4096), &pins); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil || pins.Controller.Path != self || pins.Shim.Path != filepath.Join(nativeReviewBatchRoot, "driver/share/chorus-review/executors/pi-shim/extension.mjs") {
		t.Fatal("prepared fixture launch pins name a different controller or forwarder")
	}
	control, err := prepareNativeReviewFixtureControl(protocol, assets, root, endpoint, pins.Controller, pins.Shim)
	if err != nil {
		t.Fatal(err)
	}
	configHome, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	display := nativeFixtureRead(t, filepath.Join(nativeReviewBatchRoot, "driver/review-control-display.md"), 64<<10)
	selection, err := writeNativeReviewFixtureInputs(root, configHome, control, display)
	if err != nil {
		t.Fatal(err)
	}
	product := filepath.Join(nativeReviewBatchRoot, "bundle/bin/chorus-review")
	service := Service{nativeRecipeFor: control.selectRecipe}
	result, err := service.Sing(ctx, SingInput{ExecutablePath: product, Selection: selection})
	switch os.Getenv("CHORUS057_T012_MODE") {
	case "deadline":
		checkNativeReviewDeadline(t, client, control, result, err)
		return
	case "cancel-before-ack":
		checkNativeReviewRetainedResult(t, ctx, client, control, result, err)
		return
	}
	if err != nil || result.Run == nil || result.Status == nil || *result.Status != "terminal" || result.PendingInteraction != nil || result.Outcome != "succeeded" {
		t.Fatalf("ordinary product Review did not reach terminal without recovery: %+v %v", result, err)
	}
	runDir := *result.Run
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}
	log, err := ReadReducedRunLogV2(reader, runDir)
	if err != nil || log.FirstUnreadable != nil {
		t.Fatalf("fixture log refused: %v %v", err, log.FirstUnreadable)
	}
	if len(log.State.Attempts) != 1 || log.State.Terminal == nil || len(log.State.Interactions) != 0 {
		t.Fatal("fixture did not preserve the one-attempt ordinary path")
	}
	for id, attempt := range log.State.Attempts {
		if attempt.Outcome != "accepted" || attempt.native == nil || attempt.native.assessment.RecipeID != control.recipe.ID || !nativeOrdinaryCoverage(log.State.RunID, attempt) {
			t.Fatalf("ordinary scoped facts unavailable for %s", id)
		}
	}
	// The stock CLI resumes a verified terminal state and uses its real
	// report publication adapter. No additional recipe is selected here.
	cmd := exec.CommandContext(ctx, product, "sing", "--run", runDir)
	cmd.Env = os.Environ()
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("stock report-producing readback: %v", err)
	}
	var published SingResult
	if json.Unmarshal(output, &published) != nil || published.Report == nil || published.Status == nil || *published.Status != "terminal" || *published.Report != filepath.Join(runDir, "report.md") {
		t.Fatal("stock readback did not publish the expected final report")
	}
	report := nativeFixtureRead(t, *published.Report, 1<<20)
	fmt.Printf("native_review_client=%s recipe=%s attempts=1 ordinary_scope=admitted terminal=true report_sha256=%s\n", client, control.recipe.ID, nativeReviewHex(report))
}

func nativeReviewBatchInputs(t *testing.T) (root, client string, endpoint netip.AddrPort, protocol nativeReviewProtocol) {
	t.Helper()
	mode := os.Getenv("CHORUS057_T012_MODE")
	if os.Geteuid() == 0 || os.Getenv("CHORUS057_T012_BATCH") != nativeReviewBatchRoot || mode != "stock-result-faults" {
		t.Fatal("unrecognized private native fixture")
	}
	var err error
	root, err = os.Getwd()
	if err != nil || filepath.Dir(root) != nativeReviewBatchRoot || !strings.HasPrefix(filepath.Base(root), "pf-cell.") || !nativeReviewPrivatePath(root) {
		t.Fatal("native fixture is not in its exact private case")
	}
	state, err := os.Lstat(root)
	if err != nil || !state.IsDir() || state.Mode().Perm() != 0700 {
		t.Fatal("native fixture case lost its privacy or custody")
	}
	id, err := exec.CommandContext(t.Context(), "/usr/sbin/sysctl", "-n", "hw.model").Output()
	if err != nil || !strings.HasPrefix(string(id), "VirtualMac") {
		t.Fatal("native fixture refused outside the Apple guest")
	}
	build, err := exec.CommandContext(t.Context(), "/usr/bin/sw_vers", "-buildVersion").Output()
	if err != nil || strings.TrimSpace(string(build)) != "26B131" {
		t.Fatal("unexpected guest build")
	}
	port, err := strconv.Atoi(os.Getenv("CHORUS057_T012_HELD_PORT"))
	if err != nil || port < 1024 || port > 65535 {
		t.Fatal("invalid held fixture port")
	}
	endpoint = netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(port))
	client = os.Getenv("CHORUS057_T012_CLIENT")
	switch client {
	case "pi":
		protocol = piReviewProtocol
	case "claude":
		protocol = claudeReviewProtocol
	default:
		t.Fatal("unknown native fixture client")
	}
	return
}

func nativeFixtureRead(t *testing.T, path string, bound int64) []byte {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	wire, err := io.ReadAll(io.LimitReader(file, bound+1))
	if err != nil || int64(len(wire)) > bound || len(wire) == 0 {
		t.Fatalf("fixture input outside its read bound: %s %v", path, err)
	}
	return wire
}
