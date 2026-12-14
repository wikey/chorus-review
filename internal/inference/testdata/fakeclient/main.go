// Command fakeclient is the deterministic fake MCP-native inference client
// used by offline journeys. It parses the executor request from stdin the way
// the retired controlled executor did, synthesizes the stage-appropriate
// response, then reaches the submission tool exactly like a real MCP-native
// client: it parses its MCP configuration, spawns the Chorus server
// subcommand, and calls submit_chorus_result once. The fixture's process and
// transport behavior is input to the production native owner, never a receipt.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func main() { os.Exit(runClient()) }

func runClient() int {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: fakeclient MCP_CONFIG_PATH")
		return 2
	}
	if os.Getenv("CHORUS_FIXTURE_HANG_NO_SERVER") != "" {
		// Never reaches the channel: with a short limit this exercises the
		// marker-absent timeout cell (time_limit_exceeded, never a trigger).
		time.Sleep(30 * time.Second)
	}
	input, _ := io.ReadAll(os.Stdin)
	if dir := os.Getenv("CHORUS_FIXTURE_CAPTURE_DIR"); dir != "" {
		if file, err := os.CreateTemp(dir, "payload-*.json"); err == nil {
			_, _ = file.Write(input)
			_ = file.Close()
		}
	}
	var envelope struct {
		RoleID          string `json:"role_id"`
		ExecutorRequest *struct {
			RoleID             string `json:"role_id"`
			RequestSuffixParts []struct {
				PartRef string `json:"part_ref"`
				Content []byte `json:"content"`
			} `json:"request_suffix_parts"`
		} `json:"executor_request"`
		RequestSuffixParts []struct {
			PartRef string `json:"part_ref"`
			Content []byte `json:"content"`
		} `json:"request_suffix_parts"`
	}
	_ = json.Unmarshal(input, &envelope)
	role, task := envelope.RoleID, ""
	var stageInput []byte
	suffix := envelope.RequestSuffixParts
	if envelope.ExecutorRequest != nil {
		role = envelope.ExecutorRequest.RoleID
		suffix = envelope.ExecutorRequest.RequestSuffixParts
	}
	for _, part := range suffix {
		if strings.HasPrefix(part.PartRef, "stage-input:") || strings.HasPrefix(part.PartRef, "ballot-task:") || strings.HasPrefix(part.PartRef, "counsel-task:") || strings.HasPrefix(part.PartRef, "options-task:") || strings.HasPrefix(part.PartRef, "question-generation-task:") {
			task = strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(part.PartRef, "stage-input:"), "ballot-task:"), "counsel-task:"), "options-task:"), "question-generation-task:")
			stageInput = part.Content
		}
	}
	// The review stage carries no stage-input part; behavior env vars address
	// it by the name "review" so one client serves every stage.
	effective := task
	if effective == "" {
		effective = "review"
	}
	var preboundConfig []byte
	var delayTerminated chan os.Signal
	if os.Getenv("CHORUS_FIXTURE_COOPERATIVE_DELAY") != "" {
		raw, err := os.ReadFile(os.Args[1])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		preboundConfig = raw
		delayTerminated = make(chan os.Signal, 1)
		signal.Notify(delayTerminated, syscall.SIGTERM)
		defer signal.Stop(delayTerminated)
	}
	var heldUntil func() error
	if os.Getenv("CHORUS_FIXTURE_COOPERATIVE_HOLD") != "" {
		terminated := make(chan os.Signal, 1)
		signal.Notify(terminated, syscall.SIGTERM)
		defer signal.Stop(terminated)
		heldUntil = func() error {
			leave, stopped := enterParallelHoldUntil(effective, role, terminated)
			defer leave()
			if stopped {
				return fmt.Errorf("controlled held client termination")
			}
			return nil
		}
	}
	leaveGuard, stopped := enterConcurrencyGuard(effective, role, delayTerminated)
	defer leaveGuard()
	if stopped {
		return 1
	}
	if heldUntil == nil {
		leaveHeld := enterParallelHold(effective, role)
		defer leaveHeld()
	}
	if path := os.Getenv("CHORUS_FIXTURE_COUNT_FILE"); path != "" {
		if handle, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			fmt.Fprintln(handle, "call")
			handle.Close()
		}
	}
	if delay := os.Getenv("CHORUS_FIXTURE_DELAY_TASK"); delay != "" && delay == effective {
		if !waitFixtureDelay(10*time.Second, delayTerminated) {
			return 1
		}
	}
	if delayTerminated != nil {
		signal.Stop(delayTerminated)
		select {
		case <-delayTerminated:
			return 1
		default:
		}
	}
	emptyReviewRole := os.Getenv("CHORUS_FIXTURE_EMPTY_REVIEW_ROLE")
	emptyReview := effective == "review" && emptyReviewRole != "" && (emptyReviewRole == "*" || emptyReviewRole == role)
	if marker := os.Getenv("CHORUS_FIXTURE_EMPTY_REVIEW_WHEN_FILE"); marker != "" {
		_, err := os.Stat(marker)
		emptyReview = emptyReview && err == nil
	}
	var response []byte
	malformPrefix := os.Getenv("CHORUS_FIXTURE_MALFORM_PREFIX")
	malformedFirstFamily := malformPrefix != "" && strings.HasPrefix(effective, malformPrefix) && !strings.Contains(effective, "-recovery-")
	malformedWhenMarked := false
	if marker := os.Getenv("CHORUS_FIXTURE_MALFORM_WHEN_FILE"); marker != "" && effective == "review" {
		_, err := os.Stat(marker)
		malformedWhenMarked = err == nil
	}
	switch {
	case os.Getenv("CHORUS_FIXTURE_MALFORM_TASK") == effective || taskListed(os.Getenv("CHORUS_FIXTURE_MALFORM_TASKS"), effective) || malformedFirstFamily || malformedWhenMarked:
		response = []byte(`{"chorus_fixture_malformed":true}`)
	case emptyReview:
		response = []byte(`{"findings":[]}`)
	case os.Getenv("CHORUS_FIXTURE_MODE") == "aria" && task != "":
		response = ariaStageResponse(os.Getenv("CHORUS_FIXTURE_RESPONSES"), task, stageInput)
	case task != "":
		response = stageResponse(task, role, stageInput)
	default:
		response = finding(role)
	}
	var value any
	if task != "" && task == os.Getenv("CHORUS_FIXTURE_DUPLICATE_NAME_TASK") {
		// This fixture must bypass the ordinary map decode and MCP marshal,
		// which would erase the duplicate name or change the body under test.
		key := []byte(`"rationale":`)
		if !bytes.Contains(response, key) {
			fmt.Fprintln(os.Stderr, "duplicate-name fixture lacks rationale")
			return 1
		}
		body := bytes.Replace(response, key, []byte(`"rationale":"first fixture value","rationale":`), 1)
		if err := os.WriteFile(os.Getenv("CHORUS_FIXTURE_DUPLICATE_NAME_BYTES"), body, 0600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		value = fixtureExactArguments(body)
	} else if json.Unmarshal(response, &value) != nil {
		value = map[string]any{"chorus_fixture_malformed": true}
	}
	var submitErr error
	if delayTerminated != nil {
		submitErr = submitConfigured(preboundConfig, value, heldUntil)
	} else {
		submitErr = submitObserved(os.Args[1], value, heldUntil)
	}
	if submitErr != nil {
		fmt.Fprintln(os.Stderr, submitErr)
		return 1
	}
	// CHORUS_FIXTURE_DIRTY_TASK_PREFIX leaves fixture-owned bytes in the
	// client's work directory after a successful submission. The production
	// owner then cannot establish physical cleanup for this member, exercising
	// the live capacity refusal for later captured members.
	if prefix := os.Getenv("CHORUS_FIXTURE_DIRTY_TASK_PREFIX"); prefix != "" && strings.HasPrefix(effective, prefix) {
		if err := os.WriteFile(filepath.Join(filepath.Dir(os.Args[1]), "fixture-owned-work"), []byte("fixture work\n"), 0600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	if os.Getenv("CHORUS_FIXTURE_EXIT_AFTER_SUBMIT") != "" {
		return 3
	}
	return 0
}

// enterParallelHold is fixture-only client custody, not provider telemetry. A
// test releases each held client explicitly; cancellation still uses the real
// process-group/cleanup boundary rather than asking this fixture to fake it.
func enterParallelHold(task, role string) func() {
	leave, _ := enterParallelHoldUntil(task, role, nil)
	return leave
}

func enterParallelHoldUntil(task, role string, terminated <-chan os.Signal) (func(), bool) {
	dir := os.Getenv("CHORUS_FIXTURE_PARALLEL_DIR")
	prefix := os.Getenv("CHORUS_FIXTURE_PARALLEL_TASK_PREFIX")
	if dir == "" || prefix != "" && !strings.HasPrefix(task, prefix) {
		return func() {}, false
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		panic(err)
	}
	appendEvent := func(kind string) {
		file, err := os.OpenFile(filepath.Join(dir, "events"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			panic(err)
		}
		_, err = fmt.Fprintf(file, "%s %s %s %d\n", kind, task, role, os.Getpid())
		closeErr := file.Close()
		if err != nil || closeErr != nil {
			panic("held fixture event write failed")
		}
	}
	appendEvent("start")
	deadline := time.Now().Add(60 * time.Second)
	for {
		select {
		case <-terminated:
			return func() { appendEvent("finish") }, true
		default:
		}
		if _, err := os.Stat(filepath.Join(dir, "release-"+task+"-"+role)); err == nil {
			break
		}
		if _, err := os.Stat(filepath.Join(dir, "release-"+task)); err == nil {
			break
		}
		if _, err := os.Stat(filepath.Join(dir, "release-all")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			panic("held fixture release deadline exceeded")
		}
		time.Sleep(20 * time.Millisecond)
	}
	return func() { appendEvent("finish") }, false
}

func waitFixtureDelay(delay time.Duration, terminated <-chan os.Signal) bool {
	if terminated == nil {
		time.Sleep(delay)
		return true
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-terminated:
		return false
	}
}

func enterConcurrencyGuard(task, role string, terminated <-chan os.Signal) (func(), bool) {
	dir := os.Getenv("CHORUS_FIXTURE_CONCURRENCY_DIR")
	prefix := os.Getenv("CHORUS_FIXTURE_CONCURRENCY_TASK_PREFIX")
	if dir == "" || prefix != "" && !strings.HasPrefix(task, prefix) {
		return func() {}, false
	}
	_ = os.MkdirAll(dir, 0o700)
	logPath, lockPath := filepath.Join(dir, "events"), filepath.Join(dir, "active")
	appendEvent := func(kind string) {
		if handle, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			fmt.Fprintf(handle, "%s %s %s\n", kind, task, role)
			handle.Close()
		}
	}
	if err := os.Mkdir(lockPath, 0o700); err != nil {
		if handle, openErr := os.OpenFile(filepath.Join(dir, "overlap"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); openErr == nil {
			fmt.Fprintf(handle, "%s %s\n", task, role)
			handle.Close()
		}
	}
	appendEvent("start")
	stopped := false
	if raw := os.Getenv("CHORUS_FIXTURE_CONCURRENCY_DELAY_MS"); raw != "" {
		if delay, err := strconv.Atoi(raw); err == nil && delay > 0 {
			stopped = !waitFixtureDelay(time.Duration(delay)*time.Millisecond, terminated)
		}
	}
	return func() {
		appendEvent("finish")
		_ = os.Remove(lockPath)
	}, stopped
}

type fixtureExactArguments []byte

func submit(configPath string, arguments any) error {
	return submitObserved(configPath, arguments)
}

func submitObserved(configPath string, arguments any, beforeExchange ...func() error) error {
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return err
	}
	return submitConfigured(raw, arguments, beforeExchange...)
}

func submitConfigured(raw []byte, arguments any, beforeExchange ...func() error) (err error) {
	var config struct {
		Servers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err = json.Unmarshal(raw, &config); err != nil {
		return err
	}
	var command string
	var args []string
	for _, server := range config.Servers {
		command, args = server.Command, server.Args
		break
	}
	if command == "" {
		return fmt.Errorf("mcp configuration names no server")
	}
	return runMCPCommand(command, args, os.Stderr, func(stdin io.Writer, stdout io.Reader) error {
		if len(beforeExchange) == 1 && beforeExchange[0] != nil {
			if err := beforeExchange[0](); err != nil {
				return err
			}
		}
		if os.Getenv("CHORUS_FIXTURE_WAIT_TERM_BEFORE_INITIALIZE") != "" {
			terminated := make(chan os.Signal, 1)
			signal.Notify(terminated, syscall.SIGTERM)
			defer signal.Stop(terminated)
			if ready := os.Getenv("CHORUS_FIXTURE_TERM_READY_FILE"); ready != "" {
				if err := os.WriteFile(ready, []byte("ready\n"), 0600); err != nil {
					return err
				}
			}
			<-terminated
			return fmt.Errorf("controlled pre-initialize termination")
		}
		if os.Getenv("CHORUS_FIXTURE_FAIL_BEFORE_INITIALIZE") != "" {
			return fmt.Errorf("controlled pre-initialize protocol failure")
		}
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 64<<10), 32<<20)
		send := func(id int, method string, params any) error {
			payload := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
			if params != nil {
				payload["params"] = params
			}
			encoded, _ := json.Marshal(payload)
			_, err := stdin.Write(append(encoded, '\n'))
			if err != nil {
				return err
			}
			if !scanner.Scan() {
				return fmt.Errorf("no response to %s", method)
			}
			return nil
		}
		if err := send(1, "initialize", map[string]any{"protocolVersion": "2025-06-18"}); err != nil {
			return err
		}
		if os.Getenv("CHORUS_FIXTURE_SKIP_SUBMIT") != "" {
			return nil
		}
		if body, ok := arguments.(fixtureExactArguments); ok {
			if _, err := fmt.Fprintf(stdin, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"submit_chorus_result","arguments":%s}}`+"\n", body); err != nil {
				return err
			}
			if !scanner.Scan() {
				return fmt.Errorf("no response to exact tools/call")
			}
			return nil
		}
		if err := send(2, "tools/call", map[string]any{"name": "submit_chorus_result", "arguments": arguments}); err != nil {
			return err
		}
		if os.Getenv("CHORUS_FIXTURE_SUBMIT_TWICE") != "" {
			return send(3, "tools/call", map[string]any{"name": "submit_chorus_result", "arguments": arguments})
		}
		return nil
	})
}

func runMCPCommand(command string, args []string, stderr io.Writer, exchange func(io.Writer, io.Reader) error) (err error) {
	child := exec.Command(command, args...)
	child.Stderr = stderr
	stdin, err := child.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := child.StdoutPipe()
	if err != nil {
		return errors.Join(err, stdin.Close())
	}
	if err = child.Start(); err != nil {
		return errors.Join(err, stdin.Close(), stdout.Close())
	}
	defer func() {
		closeErr := stdin.Close()
		_, drainErr := io.Copy(io.Discard, stdout)
		waitErr := child.Wait()
		err = errors.Join(err, closeErr, drainErr, waitErr)
	}()
	return exchange(stdin, stdout)
}

func stageResponse(task, role string, input []byte) []byte {
	var payload map[string]any
	_ = json.Unmarshal(input, &payload)
	if strings.HasPrefix(task, "framing-question-generation-") {
		if os.Getenv("CHORUS_FIXTURE_INVALID_TASK") == task || taskListed(os.Getenv("CHORUS_FIXTURE_INVALID_TASKS"), task) {
			return []byte(`{"invalid_question_fixture":true}`)
		}
		if os.Getenv("CHORUS_FIXTURE_EMPTY_TASK") == task {
			return []byte(`{"questions":[]}`)
		}
		findings, _ := payload["findings"].([]any)
		ballots, _ := payload["ballots"].([]any)
		if len(findings) == 0 || len(ballots) == 0 {
			return []byte(`{"invalid_question_fixture":true}`)
		}
		refs, supports, positions := []any{}, []any{}, []any{}
		for _, raw := range findings {
			row, _ := raw.(map[string]any)
			finding, _ := row["finding"].(map[string]any)
			ref, _ := finding["stable_finding_ref"].(string)
			refs = append(refs, ref)
			supports = append(supports, "finding:"+ref)
		}
		for _, raw := range ballots {
			ballot, _ := raw.(map[string]any)
			positions = append(positions, map[string]any{"role_ref": ballot["role_ref"], "ballot_refs": []any{ballot["alias"]}, "position": "Consult the original recorded ballot for this role's advisory judgments.", "qualifications": []any{"This synthetic question exercises lifecycle carriage, not substantive interpretation."}})
		}
		if os.Getenv("CHORUS_FIXTURE_SEMANTIC_BAD_TASK") == task {
			supports = append(supports, "never-presented")
		}
		question := map[string]any{"question_ref": "controlled-question-001", "text": "What bounded implementation outcome should Counsel consider?", "premise": "The supplied findings and original ballots remain advisory inputs.", "asking_now_reason": "Exercise the operator's text-answer handoff before independent Counsel.", "finding_refs": refs, "support_refs": supports, "offered_outcomes": []any{}, "role_positions": positions, "dependencies": []any{}}
		questions := []any{question}
		if os.Getenv("CHORUS_FIXTURE_THREE_QUESTIONS_TASK") == task {
			questions = []any{}
			for _, ref := range []string{"controlled-question-c", "controlled-question-a", "controlled-question-b"} {
				item := maps.Clone(question)
				item["question_ref"] = ref
				questions = append(questions, item)
			}
		}
		result, _ := json.Marshal(map[string]any{"questions": questions})
		return result
	}
	if strings.HasPrefix(task, "framing-grouping") {
		units := []any{}
		for _, raw := range payload["findings"].([]any) {
			f := raw.(map[string]any)
			alias := f["alias"]
			if os.Getenv("CHORUS_FIXTURE_INVALID_TASK") == task || taskListed(os.Getenv("CHORUS_FIXTURE_INVALID_TASKS"), task) {
				alias = "F-999999"
			}
			units = append(units, map[string]any{"finding_aliases": []any{alias}, "canonical_concern": f["concern"], "grouping_basis": "One fixture change."})
		}
		data, _ := json.Marshal(map[string]any{"units": units})
		return data
	}
	if strings.HasPrefix(task, "framing-counsel-") {
		findings, ok := payload["findings"].([]any)
		if !ok || len(findings) == 0 {
			return []byte(`{"invalid_counsel_fixture":true}`)
		}
		if os.Getenv("CHORUS_FIXTURE_INVALID_TASK") == task || taskListed(os.Getenv("CHORUS_FIXTURE_INVALID_TASKS"), task) {
			return []byte(`{"invalid_counsel_fixture":true}`)
		}
		answers := []any{}
		if questions, ok := payload["question_context"].(map[string]any); ok {
			if rows, ok := questions["answers"].([]any); ok {
				for _, raw := range rows {
					answer, _ := raw.(map[string]any)
					ref, _ := answer["question_ref"].(string)
					answers = append(answers, "answer:"+ref)
				}
			}
		}
		supportsFor := func(refs []any) []any {
			supports := append([]any{}, answers...)
			for _, ref := range refs {
				supports = append(supports, "finding:"+ref.(string))
			}
			return supports
		}
		adviceFor := func(index int, supports []any) map[string]any {
			return map[string]any{"item_ref": fmt.Sprintf("%s-item-%03d", role, index), "text": fmt.Sprintf("Inspect controlled response %d against its recorded finding partition.", index), "rationale": "Keep distinct role evidence visible through collection and recovery.", "qualifications": []any{"This synthetic lifecycle fixture does not establish useful implementation advice."}, "support_refs": supports}
		}
		items := []any{}
		for i, item := range findings {
			source := item.(map[string]any)
			finding := source["finding"].(map[string]any)
			ref := finding["stable_finding_ref"]
			refs := []any{ref}
			supports := supportsFor(refs)
			items = append(items, map[string]any{"item_ref": fmt.Sprintf("counsel-%03d", i+1), "finding_refs": refs, "resolution_basis": "options_candidate", "disposition": map[string]any{"value": "build", "rationale": "Exercise the controlled build path; the operator retains the final decision."}, "priority": map[string]any{"value": "low", "rationale": "Fixed low priority exercises the representation independently of build disposition; it is not an operational ranking."}, "effort": map[string]any{"estimate": "unknown", "basis": "This fixture supplies no implementation sizing evidence.", "uncertainty": "Actual integration work and resource needs remain unmeasured."}, "advice": []any{adviceFor(i+1, supports)}, "support_refs": supports})
		}
		if os.Getenv("CHORUS_FIXTURE_PRODUCTION_SHAPE") == "1" {
			counts := map[string][2]int{"systems_architect": {13, 42}, "product_manager": {7, 21}, "documentation_writer": {8, 20}}
			shape, found := counts[role]
			if !found || len(items) < shape[0] {
				return []byte(`{"unsupported_production_shape":true}`)
			}
			grouped := []any{}
			for i := 0; i < shape[0]; i++ {
				item := items[i].(map[string]any)
				item["item_ref"] = fmt.Sprintf("%s-item-%02d", role, i+1)
				refs := []any{}
				for j, row := range findings {
					if j%shape[0] == i {
						refs = append(refs, row.(map[string]any)["finding"].(map[string]any)["stable_finding_ref"])
					}
				}
				item["finding_refs"] = refs
				supports := supportsFor(refs)
				item["support_refs"] = supports
				advice := []any{}
				for j := i; j < shape[1]; j += shape[0] {
					advice = append(advice, adviceFor(j+1, supports))
				}
				item["advice"] = advice
				grouped = append(grouped, item)
			}
			items = grouped
		}
		// Scripted representation exercises, not semantic claims: when the
		// controlled task carries at least two assessed items, the response
		// mixes resolution bases and proposes one bundle across the first two
		// items so the E-08 boundary exercises classification, bundle-member
		// binding and per-priority counting on the same finite script.
		bundles := []any{}
		if len(items) >= 2 {
			items[len(items)-1].(map[string]any)["resolution_basis"] = "investigation_led"
			bundles = append(bundles, map[string]any{"bundle_ref": "controlled-bundle-01", "item_refs": []any{items[0].(map[string]any)["item_ref"], items[1].(map[string]any)["item_ref"]}, "rationale": "The controlled lifecycle proposes joint consideration of the first two recorded findings.", "boundaries": "Each member retains its own assessments; the grouping carries no bundle-wide rating."})
		}
		result, _ := json.Marshal(map[string]any{"perspective": map[string]any{"item_ref": "controlled-perspective", "text": "Preserve independent role contributions and their original evidence through the controlled lifecycle.", "support_refs": []any{}}, "items": items, "bundles": bundles})
		return result
	}
	if strings.HasPrefix(task, "framing-ballot-") {
		if refs, ok := payload["finding_refs"].([]any); ok {
			if len(refs) == 0 {
				return []byte(`{"invalid_raw_ballot_fixture":true}`)
			}
			judgments := []any{}
			effortCount, amendmentCount := 0, 0
			if os.Getenv("CHORUS_FIXTURE_BALLOT_COUNTS_TASK") == task {
				effortCount, _ = strconv.Atoi(os.Getenv("CHORUS_FIXTURE_BALLOT_EFFORT_COUNT"))
				amendmentCount, _ = strconv.Atoi(os.Getenv("CHORUS_FIXTURE_BALLOT_AMENDMENT_COUNT"))
			}
			for index, ref := range refs {
				if os.Getenv("CHORUS_FIXTURE_INVALID_TASK") == task || taskListed(os.Getenv("CHORUS_FIXTURE_INVALID_TASKS"), task) {
					ref = "finding-invalid"
				}
				disposition := "defer"
				if role == "product_manager" && os.Getenv("CHORUS_FIXTURE_BALLOT_CONSENSUS") == "" {
					disposition = "build"
				}
				amendments := []any{}
				if index < amendmentCount {
					amendments = append(amendments, map[string]any{"statement": "Preserve this finding boundary.", "rationale": "Source-backed fixture concern.", "finding_refs": []any{ref}})
				}
				judgments = append(judgments, map[string]any{"finding_ref": ref, "disposition": disposition, "major_effort": index < effortCount, "rationale": "Fixture advisory ballot pending operator framing.", "amendments": amendments})
			}
			data, _ := json.Marshal(map[string]any{"judgments": judgments})
			return data
		}
		positions := []any{}
		for i, raw := range payload["units"].([]any) {
			u := raw.(map[string]any)
			unitRef := u["unit_ref"]
			if os.Getenv("CHORUS_FIXTURE_INVALID_TASK") == task || taskListed(os.Getenv("CHORUS_FIXTURE_INVALID_TASKS"), task) {
				unitRef = "unit-999999"
			}
			disposition := "build"
			if role == "radical_pragmatist" && i%2 == 0 {
				disposition = "defer"
			}
			positions = append(positions, map[string]any{"unit_ref": unitRef, "disposition": disposition, "rationale": "Fixture ballot.", "major_effort": i < 1})
		}
		data, _ := json.Marshal(map[string]any{"positions": positions, "boundary_amendments": []any{}})
		return data
	}
	if strings.HasPrefix(task, "options-generate-") && payload["content"] != nil {
		if os.Getenv("CHORUS_FIXTURE_INVALID_TASK") == task || taskListed(os.Getenv("CHORUS_FIXTURE_INVALID_TASKS"), task) {
			return []byte(`{"candidates":[{"invalid":true}]}`)
		}
		location, ok := payload["source_locations"].([]any)
		if !ok || len(location) == 0 {
			return []byte(`{"invalid_selected_source":true}`)
		}
		alias := location[0].(map[string]any)["alias"].(string)
		if os.Getenv("CHORUS_FIXTURE_SEMANTIC_BAD_TASK") == task || taskListed(os.Getenv("CHORUS_FIXTURE_SEMANTIC_BAD_TASKS"), task) {
			alias = "never-presented"
		}
		tilt, _ := payload["assigned_tilt"].(map[string]any)
		maximum := int(payload["maximum_candidates"].(float64))
		if maximum < 1 || maximum > 4 {
			return []byte(`{"invalid_candidate_maximum":true}`)
		}
		candidates := []any{}
		for i := 0; i < maximum; i++ {
			emphasis := map[string]any{"problem_ref": nil, "guidance_ref": nil}
			if tilt != nil && i == 0 {
				emphasis = map[string]any{"problem_ref": tilt["problem_ref"], "guidance_ref": tilt["guidance_ref"]}
			}
			candidates = append(candidates, map[string]any{"title": fmt.Sprintf("%s selected solution %d", role, i+1), "approach": "Implement the complete selected Problem, preserving its Instructions, guidance and boundaries.", "implementation_commitments": []string{"Apply selected Problem work with captured source custody."}, "verification_expectations": []string{"Verify the selected concern and preserved boundary."}, "tradeoffs": []string{"Scope remains limited to the selected Problem."}, "residual_risks": []string{}, "source_refs": []string{alias}, "emphasis": emphasis})
		}
		data, _ := json.Marshal(map[string]any{"candidates": candidates})
		return data
	}
	if strings.HasPrefix(task, "options-generate-") {
		dims := payload["dimensions"].([]any)
		stress := []any{}
		ref := "dimension-000001"
		if len(dims) > 0 {
			ref = dims[0].(map[string]any)["dimension_ref"].(string)
		} else {
			group := payload["group"].(map[string]any)
			findings, _ := group["finding_refs"].([]any)
			evidence := []string{}
			for _, finding := range findings {
				evidence = append(evidence, finding.(string))
			}
			stress = append(stress, map[string]any{"dimension_ref": ref, "group_ref": group["group_ref"], "kind": "shared_frame", "statement": "Controlled fixture stress dimension.", "evidence_refs": evidence})
		}
		assigned, _ := payload["assigned_dimension_ref"].(string)
		if assigned != "" {
			ref = assigned
		}
		if os.Getenv("CHORUS_FIXTURE_INVALID_TASK") == task || taskListed(os.Getenv("CHORUS_FIXTURE_INVALID_TASKS"), task) {
			ref = "dimension-invalid"
		}
		candidates := []any{}
		if assigned != "" {
			all := []string{}
			for _, raw := range dims {
				all = append(all, raw.(map[string]any)["dimension_ref"].(string))
			}
			candidates = append(candidates,
				map[string]any{"title": role + " focused option", "implementation_path_summary": "Fixture focused implementation path.", "stress_dimension_refs": []string{ref}, "emphasis": "focused", "tradeoffs": []string{"Fixture tradeoff."}, "expected_changes": []string{"Apply " + role + " focused change."}, "verification_expectations": []string{"Run fixture verification."}, "residual_risks": []string{}, "source_refs": payload["source_refs"]},
				map[string]any{"title": role + " integrated option", "implementation_path_summary": "Fixture integrated implementation path.", "stress_dimension_refs": all, "emphasis": "integrated", "tradeoffs": []string{"Fixture tradeoff."}, "expected_changes": []string{"Apply " + role + " integrated change."}, "verification_expectations": []string{"Run fixture verification."}, "residual_risks": []string{}, "source_refs": payload["source_refs"]})
		} else {
			for i := 0; i < 2; i++ {
				emphasis := "focused"
				if i == 1 {
					emphasis = "open"
				}
				candidates = append(candidates, map[string]any{"title": fmt.Sprintf("%s option %d", role, i+1), "implementation_path_summary": "Fixture implementation path.", "stress_dimension_refs": []string{ref}, "emphasis": emphasis, "tradeoffs": []string{"Fixture tradeoff."}, "expected_changes": []string{fmt.Sprintf("Apply %s change %d.", role, i+1)}, "verification_expectations": []string{"Run fixture verification."}, "residual_risks": []string{}, "source_refs": payload["source_refs"]})
			}
		}
		// Non-implicit option generation consumes advertised dimensions. The
		// shared projection requires the canonical-valid self-declared catalog
		// field to be present; an empty array states that this response defines
		// no additional dimensions.
		data, _ := json.Marshal(map[string]any{"candidates": candidates, "stress_dimensions": stress})
		return data
	}
	if strings.HasPrefix(task, "options-evaluate-") {
		if os.Getenv("CHORUS_FIXTURE_INVALID_TASK") == task || taskListed(os.Getenv("CHORUS_FIXTURE_INVALID_TASKS"), task) {
			return []byte(`{"evaluations":[]}`)
		}
		rows := []any{}
		for _, raw := range payload["peer_candidates"].([]any) {
			c := raw.(map[string]any)
			candidate := c["candidate_ref"]
			if taskListed(os.Getenv("CHORUS_FIXTURE_SEMANTIC_BAD_TASKS"), task) {
				candidate = "never-presented"
			}
			rows = append(rows, map[string]any{"candidate_ref": candidate, "classifications": map[string]string{"not_supported_by_selected_unit_content": "no", "addresses_selected_unit_concern_and_work": "yes", "plan_specific_implementation_path": "yes", "respects_operator_alignment": "yes", "verification_can_prove_closure": "yes", "residual_risk_is_post_resolution": "yes", "materially_distinct_from_peer_options": "yes"}, "rationale": "Fixture evaluation."})
		}
		data, _ := json.Marshal(map[string]any{"evaluations": rows})
		return data
	}
	return []byte(`{}`)
}
func taskListed(list, task string) bool {
	for _, candidate := range strings.Split(list, ",") {
		if strings.TrimSpace(candidate) == task {
			return true
		}
	}
	return false
}

// ariaStageResponse renders the committed Aria generation fixture with the
// run's implicit-group tokens substituted. CHORUS_FIXTURE_INVALID_TASK(S)
// makes the matched task semantically invalid (an unresolved dimension ref);
// CHORUS_FIXTURE_EMPTY_TASK makes it a successful zero-candidate response for
// the operator-authored-alternative path.
func ariaStageResponse(responses, task string, input []byte) []byte {
	var payload map[string]any
	_ = json.Unmarshal(input, &payload)
	group, _ := payload["group"].(map[string]any)
	groupRef, _ := group["group_ref"].(string)
	finding0 := ""
	if findings, ok := group["finding_refs"].([]any); ok && len(findings) > 0 {
		finding0, _ = findings[0].(string)
	}
	sourceRefs, _ := json.Marshal(payload["source_refs"])
	joined := strings.TrimSuffix(strings.TrimPrefix(string(sourceRefs), "["), "]")
	name := "option-generation.json"
	if os.Getenv("CHORUS_FIXTURE_EMPTY_TASK") == task {
		name = "option-generation-empty.json"
	}
	data, err := os.ReadFile(filepath.Join(responses, name))
	if err != nil {
		os.Exit(3)
	}
	out := string(data)
	out = strings.ReplaceAll(out, "@group-ref@", groupRef)
	out = strings.ReplaceAll(out, "@finding:0@", finding0)
	out = strings.ReplaceAll(out, `"@all-source-refs@"`, joined)
	if os.Getenv("CHORUS_FIXTURE_INVALID_TASK") == task || taskListed(os.Getenv("CHORUS_FIXTURE_INVALID_TASKS"), task) {
		out = strings.Replace(out, "\"stress-dimension-000001\"", "\"stress-dimension-999999\"", 1)
	}
	return []byte(out)
}

func finding(role string) []byte {
	if role == "" {
		role = "generalist"
	}
	var count int
	switch os.Getenv("CHORUS_FIXTURE_PRODUCTION_SHAPE") {
	case "1":
		count = map[string]int{"systems_architect": 17, "generalist": 17, "product_manager": 17, "documentation_writer": 18}[role]
	case "chosen-answers":
		count = 2
	default:
		data, _ := json.Marshal(map[string]any{"findings": []any{map[string]any{"finding_type": "defect", "severity": "low", "title": "Fixture finding for " + role, "concern": "Fixture concern.", "rationale": "Fixture rationale.", "evidence": []any{map[string]any{"source_ref": "plan", "quote": "plan"}}, "suggested_action": "Inspect the fixture."}}})
		return data
	}
	findings := []any{}
	for i := 0; i < count; i++ {
		findings = append(findings, map[string]any{"finding_type": "defect", "severity": "low", "title": fmt.Sprintf("Fixture finding for %s %d", role, i+1), "concern": fmt.Sprintf("%s controlled publication concern %d.", role, i+1), "rationale": "Fixture rationale preserves evidence rather than granting authority.", "evidence": []any{map[string]any{"source_ref": "plan", "quote": "plan"}}, "suggested_action": "Inspect the fixture."})
	}
	data, _ := json.Marshal(map[string]any{"findings": findings})
	return data
}
