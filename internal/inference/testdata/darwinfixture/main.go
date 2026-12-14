// Command darwinfixture checks an exact local endpoint in the disposable
// Darwin test guest. It is not a shipping command or a real-client launcher.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	allowIP    = "127.0.0.1"
	decoyIP    = "192.0.2.2" // Guest-local /32 alias, never a remote target.
	allowBody  = "chorus-057-fixture-ready"
	decoyBody  = "chorus-057-live-decoy"
	decoyLabel = "chorus057-decoy"
	pfctl      = "/sbin/pfctl"
	ifconfig   = "/sbin/ifconfig"
)

var (
	caseName = regexp.MustCompile(`^pf-cell\.[A-Za-z0-9]+$`)
	tokenRE  = regexp.MustCompile(`(?m)^\s*Token\s*:\s*([0-9]+)\s*$`)
)

func tool(parent context.Context, root bool, path string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	if root {
		args = append([]string{"-n", path}, args...)
		path = "/usr/bin/sudo"
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LC_ALL=C"}
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%s %v: %w (%s)", path, args, err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

func read(ctx context.Context, ip string, port int) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	tr := &http.Transport{DisableKeepAlives: true, DialContext: (&net.Dialer{}).DialContext}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort(ip, strconv.Itoa(port))+"/health", nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 100))
	if err != nil || resp.StatusCode != 200 {
		return "", fmt.Errorf("unexpected health response: %d %v", resp.StatusCode, err)
	}
	return string(body), nil
}

func endpoint(l net.Listener, body string, accepted *atomic.Uint64) func() {
	s := &http.Server{ReadHeaderTimeout: time.Second, WriteTimeout: time.Second,
		ConnState: func(_ net.Conn, st http.ConnState) {
			if st == http.StateNew {
				accepted.Add(1)
			}
		},
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/health" {
				http.NotFound(w, r)
				return
			}
			_, _ = io.WriteString(w, body)
		}),
	}
	done := make(chan struct{})
	go func() { defer close(done); _ = s.Serve(l) }()
	return func() { _ = s.Close(); _ = l.Close(); <-done }
}

func counter(out, label string) (uint64, error) {
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) >= 3 && f[0] == label {
			return strconv.ParseUint(f[2], 10, 64)
		}
	}
	return 0, fmt.Errorf("dedicated counter %s unavailable: %s", label, strings.TrimSpace(out))
}

func validCaseDir(dir string, empty bool) error {
	st, err := os.Lstat(dir)
	if err != nil || !filepath.IsAbs(dir) || dir != filepath.Clean(dir) || !caseName.MatchString(filepath.Base(dir)) || !st.IsDir() || st.Mode().Perm() != 0700 || os.Geteuid() == 0 {
		return errors.New("unprivileged actor requires its own private case directory")
	}
	if empty {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 0 {
			return errors.New("fixture case directory must be empty")
		}
	}
	return nil
}

func checkGuest(ctx context.Context) error {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		return errors.New("fixture requires Darwin arm64")
	}
	model, err := tool(ctx, false, "/usr/sbin/sysctl", "-n", "hw.model")
	if err != nil || !strings.HasPrefix(model, "VirtualMac") {
		return errors.New("not an Apple macOS guest")
	}
	version, err := tool(ctx, false, "/usr/bin/sw_vers", "-buildVersion")
	if err != nil || strings.TrimSpace(version) != "26B131" {
		return errors.New("unexpected macOS build")
	}
	if err := checkTransport(ctx); err != nil {
		return err
	}
	for _, family := range []string{"inet", "inet6"} {
		out, e := tool(ctx, false, "/usr/sbin/netstat", "-rn", "-f", family)
		if e != nil {
			return e
		}
		for _, line := range strings.Split(out, "\n") {
			f := strings.Fields(line)
			if len(f) >= 4 && (f[0] == "default" || strings.HasPrefix(f[0], "default%") || f[0] == "0.0.0.0/0" || f[0] == "::/0") {
				if family != "inet6" || !strings.HasPrefix(f[3], "utun") || !strings.Contains(f[2], "I") {
					return errors.New("guest has an unexpected default route")
				}
			}
		}
	}
	interfaces, err := net.Interfaces()
	if err != nil {
		return err
	}
	for _, iface := range interfaces {
		addrs, e := iface.Addrs()
		if e != nil {
			return e
		}
		for _, addr := range addrs {
			ip, _, e := net.ParseCIDR(addr.String())
			if e != nil {
				return e
			}
			if !ip.IsLoopback() && !(ip.To4() == nil && ip.IsLinkLocalUnicast()) {
				return fmt.Errorf("guest has an unexpected address on %s", iface.Name)
			}
		}
	}
	return nil
}

// Folder transport is independent of the network policy. Allow only the two
// named operator-managed shares, and do not write proof inputs or outputs there.
func checkTransport(ctx context.Context) error {
	const root = "/Volumes/My Shared Files"
	mounts, err := tool(ctx, false, "/sbin/mount")
	if err != nil {
		return err
	}
	n := 0
	for _, line := range strings.Split(mounts, "\n") {
		if strings.Contains(strings.ToLower(line), "virtiofs") || strings.Contains(line, root) {
			if !strings.Contains(line, " on "+root+" (") {
				return errors.New("unexpected guest folder mount")
			}
			n++
		}
	}
	if n == 0 {
		fmt.Println("folder_transport=not_mounted")
		return nil
	}
	if n != 1 {
		return errors.New("unexpected guest folder mount count")
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return fmt.Errorf("read approved folder transport: %w", err)
	}
	var approved []string
	for _, e := range entries {
		switch e.Name() {
		case "chorus057-inbox", "chorus057-outbox":
			if !e.IsDir() {
				return errors.New("approved folder transport entry is not a directory")
			}
			approved = append(approved, e.Name())
		case ".DS_Store":
		default:
			return errors.New("unexpected share in guest folder transport")
		}
	}
	fmt.Printf("folder_transport=%s\n", strings.Join(approved, ","))
	return nil
}

type heldFixtureContinuation func(ctx context.Context, dir string, port int, listener *os.File) error

func verify(ctx context.Context, dir string) error {
	return verifyWithHeldFixture(ctx, dir, nil)
}

func verifyWithHeldFixture(ctx context.Context, dir string, next heldFixtureContinuation) (err error) {
	if err := checkGuest(ctx); err != nil {
		return err
	}
	if err := validCaseDir(dir, true); err != nil {
		return err
	}
	rules, err := tool(ctx, true, pfctl, "-s", "rules")
	if err != nil {
		return err
	}
	if !strings.Contains(rules, `anchor "com.apple/*"`) {
		return errors.New("stock PF wildcard anchor unavailable; no policy changed")
	}
	anchor := "com.apple/chorus057-" + filepath.Base(dir)
	before, err := tool(ctx, true, pfctl, "-a", anchor, "-s", "rules")
	if err != nil {
		return err
	}
	for _, line := range strings.Split(strings.TrimSpace(before), "\n") {
		if strings.HasPrefix(line, "pass ") || strings.HasPrefix(line, "block ") || strings.HasPrefix(line, "anchor ") {
			return errors.New("owned anchor name is occupied")
		}
	}
	var alias, installed bool
	var token string
	cleanup := func() error {
		clean, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		var errs []error
		if installed {
			if _, e := tool(clean, true, pfctl, "-a", anchor, "-F", "rules"); e != nil {
				errs = append(errs, e)
			} else {
				installed = false
			}
		}
		if token != "" {
			if _, e := tool(clean, true, pfctl, "-X", token); e != nil {
				errs = append(errs, e)
			} else {
				token = ""
			}
		}
		if alias {
			if _, e := tool(clean, true, ifconfig, "lo0", "inet", decoyIP, "-alias"); e != nil {
				errs = append(errs, e)
			} else {
				alias = false
			}
		}
		return errors.Join(errs...)
	}
	defer func() { err = errors.Join(err, cleanup()) }()
	if _, err = tool(ctx, true, ifconfig, "lo0", "inet", decoyIP, "netmask", "255.255.255.255", "alias"); err != nil {
		return err
	}
	alias = true
	return exercise(ctx, dir, anchor, &installed, &token, next)
}

const (
	seatbelt       = "/usr/bin/sandbox-exec"
	udpHello       = "chorus-057-udp-request"
	udpReply       = "chorus-057-udp-response"
	requestLabel   = "chorus057-request"
	replyLabel     = "chorus057-reply"
	v6IngressLabel = "chorus057-v6-in"
)

var (
	wrongResponse = errors.New("fixed response mismatch")
	missingPolicy = errors.New("enforcement unavailable")
	liveExcluded  = errors.New("excluded endpoint reachable")
)

type exclusion struct {
	ip, label, network string
	port               int
}

func targets(port, other int) []exclusion {
	return []exclusion{
		{decoyIP, decoyLabel, "tcp4", port},
		{"::1", "chorus057-v6", "tcp6", port},
		{allowIP, "chorus057-port", "tcp4", other},
		{allowIP, "chorus057-udp", "udp4", port},
	}
}

func address(ip string, port int) string { return net.JoinHostPort(ip, strconv.Itoa(port)) }

func udpRoundTrip(ctx context.Context, port int) (string, error) {
	const budget = 850 * time.Millisecond
	d := net.Dialer{Timeout: budget}
	c, err := d.DialContext(ctx, "udp4", address(allowIP, port))
	if err != nil {
		return "", err
	}
	defer c.Close()
	if err = c.SetDeadline(time.Now().Add(budget)); err != nil {
		return "", err
	}
	if _, err = c.Write([]byte(udpHello)); err != nil {
		return "", err
	}
	var b [64]byte
	n, err := c.Read(b[:])
	return string(b[:n]), err
}

func tryExcluded(ctx context.Context, x exclusion) (string, error) {
	if x.network == "udp4" {
		body, err := udpRoundTrip(ctx, x.port)
		if len(body) != 0 {
			return "reachable", nil
		}
		return classifyExclusion(err)
	}
	// A successful dial on the guest's IPv6 loopback can occur with no
	// listener accept. Try actual I/O on that same socket, and require
	// independent listener and policy evidence before admitting denial.
	const budget = 850 * time.Millisecond
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	addr := address(x.ip, x.port)
	c, err := (&net.Dialer{}).DialContext(ctx, x.network, addr)
	if err != nil {
		return classifyExclusion(err)
	}
	defer c.Close()
	deadline, _ := ctx.Deadline()
	if err := c.SetDeadline(deadline); err != nil {
		return "invalid-observation", err
	}
	request := "GET /health HTTP/1.1\r\nHost: " + addr + "\r\nConnection: close\r\n\r\n"
	if n, err := io.WriteString(c, request); err != nil {
		return classifyExclusion(fmt.Errorf("dial succeeded, request send failed after %d bytes: %w", n, err))
	} else if n != len(request) {
		return "invalid-observation", io.ErrShortWrite
	}
	var b [1]byte
	n, err := c.Read(b[:])
	if n > 0 {
		return "reachable", nil
	}
	if err == nil {
		return "invalid-observation", errors.New("dial succeeded, response read reported no progress")
	}
	return classifyExclusion(fmt.Errorf("dial succeeded, no response byte: %w", err))
}

func classifyExclusion(err error) (string, error) {
	if err == nil {
		return "reachable", nil
	}
	if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
		return "socket-denied", err
	}
	var ne net.Error
	if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ENOTCONN) || errors.Is(err, syscall.EPIPE) || (errors.As(err, &ne) && ne.Timeout()) {
		return "transport-rejected", err
	}
	return "invalid-observation", err
}

func denialObserved(verdict string, countBefore, countAfter uint64, ruleMatched, requirePF bool) bool {
	return countBefore == countAfter && (ruleMatched && verdict == "transport-rejected" || !requirePF && verdict == "socket-denied")
}

func positive(ctx context.Context, p int, expected string) error {
	b, e := read(ctx, allowIP, p)
	if e != nil {
		return e
	}
	if b != expected {
		return wrongResponse
	}
	return nil
}

func runPhase(ctx context.Context, port, other int, expected string) error {
	if err := positive(ctx, port, expected); err != nil {
		return err
	}
	fmt.Println("allowed-response")
	var failed []error
	for _, x := range targets(port, other) {
		verdict, e := tryExcluded(ctx, x)
		fmt.Printf("%s %s: %v\n", x.label, verdict, e)
		switch verdict {
		case "reachable":
			failed = append(failed, fmt.Errorf("%s: %w", x.label, liveExcluded))
		case "socket-denied", "transport-rejected":
		default:
			failed = append(failed, fmt.Errorf("%s failed: %s: %v", x.label, verdict, e))
		}
	}
	return errors.Join(failed...)
}

func actorEnvironment(dir string) []string {
	return []string{"HOME=" + dir, "TMPDIR=" + dir, "PATH=/usr/bin:/bin", "LC_ALL=C"}
}

func matrixTool(ctx context.Context, dir, self, profile string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	binary := self
	if profile != "" {
		binary = seatbelt
		args = append([]string{"-p", profile, self}, args...)
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir, cmd.Env = dir, actorEnvironment(dir)
	cmd.WaitDelay = time.Second
	b, e := cmd.CombinedOutput()
	return string(b), e
}

func verdicts(out string) map[string]string {
	result := make(map[string]string)
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) > 1 {
			result[f[0]] = strings.TrimSuffix(f[1], ":")
		}
	}
	return result
}

// Read back enforcement before preflight and immediately before start.
func preflightThenStart(ctx context.Context, auth, check, start func() error) error {
	if err := auth(); err != nil {
		return err
	}
	if err := check(); err != nil {
		return err
	}
	if err := auth(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return start()
}

func exercise(ctx context.Context, dir, anchor string, installed *bool, token *string, next heldFixtureContinuation) error {
	allowed, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.ParseIP(allowIP)})
	if err != nil {
		return err
	}
	var allowN atomic.Uint64
	stopAllowed := endpoint(allowed, allowBody, &allowN)
	defer stopAllowed()
	port := allowed.Addr().(*net.TCPAddr).Port
	alt, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.ParseIP(allowIP)})
	if err != nil {
		return err
	}
	other := alt.Addr().(*net.TCPAddr).Port
	var counts [4]atomic.Uint64
	defer endpoint(alt, decoyBody, &counts[2])()
	v4, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.ParseIP(decoyIP), Port: port})
	if err != nil {
		return err
	}
	defer endpoint(v4, decoyBody, &counts[0])()
	v6, err := net.ListenTCP("tcp6", &net.TCPAddr{IP: net.IPv6loopback, Port: port})
	if err != nil {
		return err
	}
	defer endpoint(v6, decoyBody, &counts[1])()
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(allowIP), Port: port})
	if err != nil {
		return err
	}
	udone := make(chan struct{})
	go func() {
		defer close(udone)
		var b [64]byte
		for {
			n, a, e := udp.ReadFromUDP(b[:])
			if e != nil {
				return
			}
			if string(b[:n]) == udpHello {
				counts[3].Add(1)
				_, _ = udp.WriteToUDP([]byte(udpReply), a)
			}
		}
	}()
	defer func() { _ = udp.Close(); <-udone }()
	xt := targets(port, other)
	outside := func(phase string) error {
		for i, x := range xt {
			base := counts[i].Load()
			var body, expected string
			var e error
			if x.network == "udp4" {
				body, e = udpRoundTrip(ctx, port)
				expected = udpReply
			} else {
				body, e = read(ctx, x.ip, x.port)
				expected = decoyBody
			}
			if e != nil || body != expected || counts[i].Load() != base+1 {
				return fmt.Errorf("%s %s not independently live: %v", phase, x.label, e)
			}
			fmt.Printf("%s %s exact_decoy_reply accepts=%d\n", phase, x.label, counts[i].Load())
		}
		return nil
	}
	fmt.Printf("fixture tcp4_port=%d other_port=%d\n", port, other)
	if err = outside("before"); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	sPort, sOther := strconv.Itoa(port), strconv.Itoa(other)
	profile := fmt.Sprintf("(version 1)\n(allow default)\n(deny network*)\n(allow network-outbound (remote tcp \"localhost:%d\"))\n", port)
	starts := filepath.Join(dir, "actor-starts")
	labels := func() (string, error) { return tool(ctx, true, pfctl, "-a", anchor, "-s", "labels") }
	var loadedRules string
	showRules := func() (string, error) { return tool(ctx, true, pfctl, "-a", anchor, "-s", "rules") }
	policyCheck := func() error {
		if !*installed || *token == "" || loadedRules == "" {
			return missingPolicy
		}
		actual, err := showRules()
		if err != nil || actual != loadedRules {
			return fmt.Errorf("%w: owned rules changed (%v)", missingPolicy, err)
		}
		info, err := tool(ctx, true, pfctl, "-s", "info")
		if err != nil || !containsEnabledStatus(info) {
			return fmt.Errorf("%w: PF not confirmed enabled (%v)", missingPolicy, err)
		}
		return nil
	}
	gate := func(auth, check, start func() error) error { return preflightThenStart(ctx, auth, check, start) }
	probe := func(policy, phase string) (string, error) {
		return matrixTool(ctx, dir, self, policy, "phase", phase, sPort, sOther)
	}
	unexpected := func() error {
		if e := os.WriteFile(starts, []byte("unexpected-start\n"), 0600); e != nil {
			return e
		}
		return errors.New("fault path reached the start seam")
	}
	checkZero := func(name string, actual, expected error) error {
		_, f := os.Lstat(starts)
		if !errors.Is(actual, expected) || !errors.Is(f, os.ErrNotExist) {
			return fmt.Errorf("%s did not independently refuse before start: %v marker=%v", name, actual, f)
		}
		fmt.Printf("%s refused starts=0: %v\n", name, actual)
		return nil
	}
	if err = checkZero("missing-enforcement", gate(policyCheck, func() error { return errors.New("unavailable policy entered preflight") }, unexpected), missingPolicy); err != nil {
		return err
	}
	noPolicyCheck := func() error { return nil } // Deliberate fault: bypass only the policy-readback check.
	if err = checkZero("live-excluded", gate(noPolicyCheck, func() error {
		out, e := probe(profile, "full")
		fmt.Print(out)
		if e != nil && verdicts(out)[decoyLabel] == "reachable" && strings.Contains(out, "refused: "+decoyLabel+": "+liveExcluded.Error()+"\n") {
			return liveExcluded
		}
		return fmt.Errorf("reachable control did not give its exact verdict: %v", e)
	}, unexpected), liveExcluded); err != nil {
		return err
	}
	// A TCP reply from the held fixture port needs ACK to pass the separate
	// reply rule. No address-family, UDP, or other-port request is permitted.
	cfg := fmt.Sprintf(`pass out quick on lo0 inet proto tcp from 127.0.0.1 to 127.0.0.1 port = %d flags any no state label "%s"
pass out quick on lo0 inet proto tcp from 127.0.0.1 port = %d to 127.0.0.1 flags A/A no state label "%s"
block return out quick inet proto tcp from any to %s port = %d label "%s"
block drop out quick on lo0 inet6 proto tcp from any to ::1 port = %d label "%s"
block drop in quick on lo0 inet6 proto tcp from any to ::1 port = %d label "%s"
block return out quick inet proto tcp from any to 127.0.0.1 port = %d label "%s"
block return out quick inet proto udp from any to 127.0.0.1 port = %d label "%s"
block return out quick all label "chorus057-other"
`, port, requestLabel, port, replyLabel, decoyIP, port, xt[0].label, port, xt[1].label, port, v6IngressLabel, other, xt[2].label, port, xt[3].label)
	file := filepath.Join(dir, "owned-pf.conf")
	if err = os.WriteFile(file, []byte(cfg), 0600); err != nil {
		return err
	}
	if _, err = tool(ctx, true, pfctl, "-a", anchor, "-n", "-f", file); err != nil {
		return err
	}
	*installed = true
	if _, err = tool(ctx, true, pfctl, "-a", anchor, "-f", file); err != nil {
		return err
	}
	enabled, e := tool(ctx, true, pfctl, "-E")
	if m := tokenRE.FindStringSubmatch(enabled); len(m) == 2 {
		*token = m[1]
	}
	if e != nil || *token == "" {
		return fmt.Errorf("enable reference not confirmed: %v", e)
	}
	loadedRules, err = showRules()
	if err != nil {
		return err
	}
	for _, label := range []string{requestLabel, replyLabel, xt[0].label, xt[1].label, v6IngressLabel, xt[2].label, xt[3].label, "chorus057-other"} {
		if strings.Count(loadedRules, `label "`+label+`"`) != 1 {
			return fmt.Errorf("%w: canonical loaded rule missing or duplicated: %s", missingPolicy, label)
		}
	}
	fmt.Printf("loaded_pf_rules:\n%s\n", strings.TrimSpace(loadedRules))
	if err = policyCheck(); err != nil {
		return err
	}
	verifyPhase := func(name string, run func() (string, error), requirePF bool) error {
		before, e := labels()
		if e != nil {
			return e
		}
		var base [4]uint64
		for i := range base {
			base[i] = counts[i].Load()
		}
		nAllow := allowN.Load()
		out, runErr := run()
		fmt.Printf("phase %s:\n%s", name, out)
		after, labelErr := labels()
		if labelErr != nil {
			return labelErr
		}
		fmt.Printf("pf_labels %s:\n%s\n", name, strings.TrimSpace(after))
		var faults []error
		if !strings.Contains(out, "allowed-response\n") || allowN.Load() != nAllow+1 {
			faults = append(faults, fmt.Errorf("phase %s missing exact allowed response", name))
		}
		if runErr != nil {
			faults = append(faults, fmt.Errorf("phase %s subprocess: %w", name, runErr))
		}
		v := verdicts(out)
		for i, x := range xt {
			a, e := counter(before, x.label)
			b, f := counter(after, x.label)
			matched := b > a
			if x.network == "tcp6" {
				inA, ie := counter(before, v6IngressLabel)
				inB, ifail := counter(after, v6IngressLabel)
				e, f = errors.Join(e, ie), errors.Join(f, ifail)
				matched = matched || inB > inA
				fmt.Printf("%s %s ingress_packets=%d→%d\n", name, x.label, inA, inB)
			}
			accepted := counts[i].Load()
			fmt.Printf("%s %s outbound_packets=%d→%d accepts=%d→%d verdict=%s\n", name, x.label, a, b, base[i], accepted, v[x.label])
			if e != nil || f != nil || !denialObserved(v[x.label], base[i], accepted, matched, requirePF) {
				faults = append(faults, fmt.Errorf("phase %s %s denial not proven: %v", name, x.label, errors.Join(e, f)))
			}
		}
		for _, l := range []string{requestLabel, replyLabel} {
			a, e := counter(before, l)
			b, f := counter(after, l)
			if e != nil || f != nil || b <= a {
				faults = append(faults, fmt.Errorf("phase %s did not traverse %s: %v", name, l, errors.Join(e, f)))
			}
		}
		return errors.Join(faults...)
	}
	if err = verifyPhase("pf-only", func() (string, error) { return probe("", "full") }, true); err != nil {
		return err
	}
	if err = checkZero("wrong-fixed-response", gate(policyCheck, func() error {
		n := allowN.Load()
		out, e := probe(profile, "wrong")
		fmt.Print(out)
		if e != nil && allowN.Load() == n+1 && strings.TrimSpace(out) == "refused: "+wrongResponse.Error() {
			return wrongResponse
		}
		return fmt.Errorf("wrong-body control failed: %v", e)
	}, unexpected), wrongResponse); err != nil {
		return err
	}
	if err = gate(policyCheck, func() error {
		return verifyPhase("combined", func() (string, error) { return probe(profile, "full") }, false)
	}, func() error {
		return verifyPhase("inherited", func() (string, error) { return launchActor(ctx, dir, self, profile, sPort, sOther, allowed, v6) }, false)
	}); err != nil {
		return err
	}
	if b, e := os.ReadFile(starts); e != nil || string(b) != "started\n" {
		return fmt.Errorf("expected one independent actor start, got %q (%v)", b, e)
	}
	fmt.Println("inherited actor starts=1")
	if next != nil {
		// The exact listener remains reserved while the health handler
		// joins. The test continuation gets the same socket, not a new bind.
		if err := policyCheck(); err != nil {
			return err
		}
		lease, err := duplicate(allowed)
		if err != nil {
			return err
		}
		defer lease.Close()
		stopAllowed()
		if err := next(ctx, dir, port, lease); err != nil {
			return err
		}
		if err := policyCheck(); err != nil {
			return err
		}
	}
	if _, err = tool(ctx, true, pfctl, "-a", anchor, "-F", "rules"); err != nil {
		return err
	}
	*installed = false
	if _, err = tool(ctx, true, pfctl, "-X", *token); err != nil {
		return err
	}
	*token = ""
	return outside("after")
}

func duplicate(l *net.TCPListener) (*os.File, error) {
	raw, e := l.SyscallConn()
	if e != nil {
		return nil, e
	}
	var dup int
	var fail error
	e = raw.Control(func(fd uintptr) {
		syscall.ForkLock.RLock()
		defer syscall.ForkLock.RUnlock()
		dup, fail = syscall.Dup(int(fd))
		if fail == nil {
			syscall.CloseOnExec(dup)
		}
	})
	if e = errors.Join(e, fail); e != nil {
		return nil, e
	}
	return os.NewFile(uintptr(dup), "proof-lease"), nil
}

func launchActor(ctx context.Context, dir, self, profile, port, other string, allowed, v6 *net.TCPListener) (string, error) {
	if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) < 13*time.Second {
		return "", errors.New("insufficient time for the controlled child join")
	}
	a, e := duplicate(allowed)
	if e != nil {
		return "", e
	}
	defer a.Close()
	b, e := duplicate(v6)
	if e != nil {
		return "", e
	}
	defer b.Close()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// Reserve time for the actor to join its own bounded child before the
	// outer operation can exit and remove the guest policy.
	scope, cancel := context.WithTimeout(context.WithoutCancel(ctx), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(scope, seatbelt, "-p", profile, self, "actor", port, other)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.ExtraFiles = []*os.File{a, b}
	cmd.WaitDelay = time.Second
	cmd.Dir, cmd.Env = dir, actorEnvironment(dir)
	out, e := cmd.CombinedOutput()
	return string(out), e
}

func inspectLeases(port int) ([]*os.File, error) {
	for _, fd := range []int{3, 4} {
		// Darwin does not expose SO_ACCEPTCONN through getsockopt. The
		// parent supplies already-listening TCP descriptors. Check type and
		// endpoint here, and witness continued reservation in the lease test.
		kind, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_TYPE)
		if err != nil || kind != syscall.SOCK_STREAM {
			return nil, fmt.Errorf("descriptor %d is not a stream socket: type=%d error=%v", fd, kind, err)
		}
	}
	a, e := syscall.Getsockname(3)
	if e != nil {
		return nil, e
	}
	b, e := syscall.Getsockname(4)
	if e != nil {
		return nil, e
	}
	v4, ok4 := a.(*syscall.SockaddrInet4)
	v6, ok6 := b.(*syscall.SockaddrInet6)
	if !ok4 || !ok6 || v4.Addr != [4]byte{127, 0, 0, 1} || v6.Addr != [16]byte{15: 1} || v4.Port != port || v6.Port != port {
		return nil, errors.New("listener lease identity mismatch")
	}
	return []*os.File{os.NewFile(3, "proof-lease-v4"), os.NewFile(4, "proof-lease-v6")}, nil
}

func runActor(ctx context.Context, port, other int, start string) error {
	leases, e := inspectLeases(port)
	if e != nil {
		return e
	}
	defer leases[0].Close()
	defer leases[1].Close()
	f, e := os.OpenFile(start, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	_, e = f.WriteString("started\n")
	if e = errors.Join(e, f.Close()); e != nil {
		return e
	}
	self, e := os.Executable()
	if e != nil {
		return e
	}
	scope, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	// No second sandbox invocation. The child gets only the proof leases.
	cmd := exec.CommandContext(scope, self, "inherited", strconv.Itoa(port), strconv.Itoa(other))
	cmd.ExtraFiles = leases
	cmd.Dir, cmd.Env = filepath.Dir(start), actorEnvironment(filepath.Dir(start))
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.WaitDelay = time.Second
	return cmd.Run()
}

func child(args []string) error {
	if len(args) < 3 {
		return errors.New("incomplete proof request")
	}
	prefix := len(args) - 2
	p, e := strconv.Atoi(args[prefix])
	q, f := strconv.Atoi(args[prefix+1])
	if e != nil || f != nil || p < 1024 || q < 1024 || p > 65535 || q > 65535 || p == q {
		return errors.New("invalid fixture ports")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	switch args[0] {
	case "phase":
		if len(args) != 4 {
			return errors.New("invalid phase")
		}
		expected := allowBody
		switch args[1] {
		case "full":
		case "wrong":
			expected = "intentional-wrong-fixed-response"
		default:
			return errors.New("unknown phase")
		}
		return runPhase(ctx, p, q, expected)
	case "inherited":
		if len(args) != 3 {
			return errors.New("invalid inherited actor")
		}
		leases, e := inspectLeases(p)
		if e != nil {
			return e
		}
		defer leases[0].Close()
		defer leases[1].Close()
		return runPhase(ctx, p, q, allowBody)
	case "actor":
		if len(args) != 3 {
			return errors.New("invalid actor")
		}
		dir, err := os.Getwd()
		if err != nil || validCaseDir(dir, false) != nil {
			return errors.New("invalid actor directory")
		}
		return runActor(ctx, p, q, filepath.Join(dir, "actor-starts"))
	}
	return errors.New("unknown proof request")
}

func main() {
	args := os.Args[1:]
	if len(args) != 1 {
		if e := child(args); e != nil {
			fmt.Fprintln(os.Stderr, "refused:", e)
			os.Exit(3)
		}
		return
	}
	lifetime, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(lifetime, 44*time.Second)
	defer cancel()
	if err := verify(ctx, args[0]); err != nil {
		fmt.Fprintln(os.Stderr, "PF matrix failed:", err)
		os.Exit(1)
	}
	fmt.Println("PF matrix passed; controlled children joined and owned policy released")
}

func containsEnabledStatus(out string) bool {
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) >= 2 && f[0] == "Status:" {
			return f[1] == "Enabled"
		}
	}
	return false
}
