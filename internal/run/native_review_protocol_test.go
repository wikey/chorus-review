package run

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// These are provider-free fixtures for the two characterized native client
// protocols. This file does not open sockets or acquire launch authority.
const (
	nativeReviewFixtureKey  = "fixture-not-a-secret"
	nativeReviewFixtureBody = `{"findings":[]}`
	nativeReviewBadBody     = `{"findings":"fixture-invalid"}`
	nativeReviewRequestMax  = 2 << 20
	piFixtureTool           = "submit_chorus_result"
	claudeFixtureTool       = "mcp__chorus__submit_chorus_result"
	fixtureToolID           = "toolu_review_fixture"
)

type nativeReviewProtocol uint8

const (
	piReviewProtocol nativeReviewProtocol = iota + 1
	claudeReviewProtocol
)

type nativeReviewProvider struct {
	protocol                                nativeReviewProtocol
	limit                                   int64
	requests                                atomic.Int64
	model                                   atomic.Int64
	aux                                     atomic.Int64
	refused                                 atomic.Int64
	routing                                 nativeReviewRoutingRefusals
	holdModel                               func(*http.Request)
	resultFault                             func() string
	missing, malformed, ownerLoss, retained atomic.Int64
}

// Counters report predicates, never request values. One refusal can fail more
// than one predicate. These observations do not change fixture admission.
type nativeReviewRoutingRefusals struct {
	method, query, escapedPath, route atomic.Int64
}

func (r *nativeReviewRoutingRefusals) String() string {
	return fmt.Sprintf("method=%d query=%d escaped_path=%d route=%d", r.method.Load(), r.query.Load(), r.escapedPath.Load(), r.route.Load())
}

type nativeReviewRequest struct {
	Stream bool `json:"stream"`
	Tools  []struct {
		Name     string `json:"name"`
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	} `json:"tools"`
	Messages []struct {
		Role       string          `json:"role"`
		ToolCallID string          `json:"tool_call_id"`
		Content    json.RawMessage `json:"content"`
	} `json:"messages"`
}

func (s *nativeReviewProvider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	refuse := func(status int) {
		s.refused.Add(1)
		http.Error(w, "fixture request refused", status)
	}
	isClaude := s.protocol == claudeReviewProtocol
	aux := isClaude && r.URL.Path == "/v1/messages/count_tokens"
	badMethod := r.Method != http.MethodPost
	claudeRoute := isClaude && (aux || r.URL.Path == "/v1/messages")
	// The pinned Claude SDK adds this literal query on its beta messages and
	// token-count endpoints. It does not select an upstream route here.
	badQuery := r.URL.RawQuery != "" && !(claudeRoute && r.URL.RawQuery == "beta=true")
	badEscape := r.URL.RawPath != ""
	badRoute := !claudeRoute && !(s.protocol == piReviewProtocol && r.URL.Path == "/v1/chat/completions")
	if badMethod || badQuery || badEscape || badRoute {
		if badMethod {
			s.routing.method.Add(1)
		}
		if badQuery {
			s.routing.query.Add(1)
		}
		if badEscape {
			s.routing.escapedPath.Add(1)
		}
		if badRoute {
			s.routing.route.Add(1)
		}
		refuse(http.StatusNotFound)
		return
	}
	if s.limit < 1 || s.limit > 64 || s.requests.Add(1) > s.limit {
		refuse(http.StatusTooManyRequests)
		return
	}
	if isClaude {
		if r.Header.Get("Authorization") != "" || !singleFixtureHeader(r, "X-Api-Key", nativeReviewFixtureKey) {
			refuse(http.StatusForbidden)
			return
		}
	} else if r.Header.Get("X-Api-Key") != "" || !singleFixtureHeader(r, "Authorization", "Bearer "+nativeReviewFixtureKey) {
		refuse(http.StatusForbidden)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, nativeReviewRequestMax+1))
	var req nativeReviewRequest
	if err != nil || len(body) > nativeReviewRequestMax || json.Unmarshal(body, &req) != nil || len(req.Messages) == 0 {
		refuse(http.StatusBadRequest)
		return
	}
	if (!aux || len(req.Tools) != 0) && !req.onlyFixtureTools(s.protocol) {
		refuse(http.StatusBadRequest)
		return
	}
	if aux {
		s.aux.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"input_tokens":1}`)
		return
	}
	fault := ""
	if s.resultFault != nil {
		fault = s.resultFault()
		if fault != "missing" && fault != "malformed" && fault != "owner-loss" && fault != "retained-pipe" {
			refuse(http.StatusConflict)
			return
		}
	}
	done, ok := req.submitted(s.protocol, fault == "malformed")
	if !ok {
		refuse(http.StatusBadRequest)
		return
	}
	if !isClaude && !req.Stream {
		refuse(http.StatusBadRequest)
		return
	}
	submission := nativeReviewFixtureBody
	switch fault {
	case "missing":
		if done || s.missing.Add(1) != 1 {
			refuse(http.StatusConflict)
			return
		}
		done = true
	case "malformed":
		turn := s.malformed.Add(1)
		if (turn == 1 && done) || (turn == 2 && !done) || turn > 2 {
			refuse(http.StatusConflict)
			return
		}
		submission = nativeReviewBadBody
	case "owner-loss":
		if done || s.ownerLoss.Add(1) != 1 {
			refuse(http.StatusConflict)
			return
		}
		done = true
	case "retained-pipe":
		s.retained.Add(1)
	}
	s.model.Add(1)
	if s.holdModel != nil {
		s.holdModel(r)
		return
	}
	if isClaude {
		writeClaudeFixtureTurn(w, req.Stream, done, submission)
	} else {
		writePiFixtureTurn(w, done, submission)
	}
}

func singleFixtureHeader(r *http.Request, name, want string) bool {
	values := r.Header.Values(name)
	return len(values) == 1 && values[0] == want
}

func (r nativeReviewRequest) onlyFixtureTools(protocol nativeReviewProtocol) bool {
	want := piFixtureTool
	if protocol == claudeReviewProtocol {
		want = claudeFixtureTool
	}
	seen, ending := false, false
	for _, tool := range r.Tools {
		name := tool.Name
		if protocol == piReviewProtocol {
			if name != "" {
				return false
			}
			name = tool.Function.Name
		} else if tool.Function.Name != "" {
			return false
		}
		switch {
		case name == want && !seen:
			seen = true
		case protocol == claudeReviewProtocol && name == "EndConversation" && !ending:
			// The pinned client may include an inert ending marker.
			ending = true
		default:
			return false
		}
	}
	return seen
}

func (r nativeReviewRequest) submitted(protocol nativeReviewProtocol, allowFixtureError bool) (present, valid bool) {
	for _, message := range r.Messages {
		if protocol == piReviewProtocol && message.Role == "tool" {
			if present || message.ToolCallID != fixtureToolID {
				return false, false
			}
			present = true
		}
		if protocol != claudeReviewProtocol || !bytes.HasPrefix(bytes.TrimSpace(message.Content), []byte{'['}) {
			continue
		}
		var blocks []struct {
			Type      string `json:"type"`
			ToolUseID string `json:"tool_use_id"`
			IsError   bool   `json:"is_error"`
		}
		if json.Unmarshal(message.Content, &blocks) != nil {
			return false, false
		}
		for _, block := range blocks {
			if block.Type == "tool_result" {
				if present || block.ToolUseID != fixtureToolID || block.IsError && !allowFixtureError {
					return false, false
				}
				present = true
			}
		}
	}
	return present, true
}

func writePiFixtureTurn(w http.ResponseWriter, done bool, submission string) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	var delta map[string]any
	reason := "tool_calls"
	if done {
		delta, reason = map[string]any{"role": "assistant", "content": "fixture complete"}, "stop"
	} else {
		delta = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{
			"index": 0, "id": fixtureToolID, "type": "function", "function": map[string]any{"name": piFixtureTool, "arguments": submission},
		}}}
	}
	emit := func(delta map[string]any, finish any) {
		fixtureSSE(w, "", map[string]any{
			"id": "chatcmpl-review-fixture", "object": "chat.completion.chunk", "created": 1, "model": "fixture",
			"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}},
		})
	}
	emit(delta, nil)
	emit(map[string]any{}, reason)
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
}

func writeClaudeFixtureTurn(w http.ResponseWriter, stream, done bool, submission string) {
	reason := "tool_use"
	block := map[string]any{"type": "tool_use", "name": claudeFixtureTool, "id": fixtureToolID, "input": json.RawMessage(submission)}
	delta := map[string]any{"type": "input_json_delta", "partial_json": submission}
	if done {
		reason = "end_turn"
		block = map[string]any{"type": "text", "text": "fixture complete"}
		delta = map[string]any{"type": "text_delta", "text": "fixture complete"}
	}
	message := map[string]any{"id": "msg_review_fixture", "type": "message", "role": "assistant", "model": "claude-sonnet-4-6", "stop_sequence": nil}
	if !stream {
		w.Header().Set("Content-Type", "application/json")
		message["content"], message["stop_reason"], message["usage"] = []any{block}, reason, map[string]int{"input_tokens": 1, "output_tokens": 1}
		_ = json.NewEncoder(w).Encode(message)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	message["content"], message["stop_reason"], message["usage"] = []any{}, nil, map[string]int{"input_tokens": 1, "output_tokens": 0}
	fixtureSSE(w, "message_start", map[string]any{"message": message})
	if done {
		block["text"] = ""
	} else {
		block["input"] = map[string]any{}
	}
	fixtureSSE(w, "content_block_start", map[string]any{"index": 0, "content_block": block})
	fixtureSSE(w, "content_block_delta", map[string]any{"index": 0, "delta": delta})
	fixtureSSE(w, "content_block_stop", map[string]any{"index": 0})
	fixtureSSE(w, "message_delta", map[string]any{"delta": map[string]any{"stop_reason": reason, "stop_sequence": nil}, "usage": map[string]int{"output_tokens": 1}})
	fixtureSSE(w, "message_stop", map[string]any{})
}

func fixtureSSE(w http.ResponseWriter, event string, object map[string]any) {
	if event != "" {
		object["type"] = event
		_, _ = fmt.Fprintf(w, "event: %s\n", event)
	}
	body, _ := json.Marshal(object)
	_, _ = fmt.Fprintf(w, "data: %s\n\n", body)
}

func TestNativeReviewRoutingDiagnostics057(t *testing.T) {
	const piPath = "/v1/chat/completions"
	for _, tc := range []struct {
		name, method, path, want string
	}{
		{"method", http.MethodGet, piPath, "method=1 query=0 escaped_path=0 route=0"},
		{"query", http.MethodPost, piPath + "?fixture=unexpected", "method=0 query=1 escaped_path=0 route=0"},
		{"pi-beta-query", http.MethodPost, piPath + "?beta=true", "method=0 query=1 escaped_path=0 route=0"},
		{"escaped-path", http.MethodPost, "/v1/%63hat/completions", "method=0 query=0 escaped_path=1 route=0"},
		{"route", http.MethodPost, "/chat/completions", "method=0 query=0 escaped_path=0 route=1"},
		{"combined", http.MethodGet, "/elsewhere?fixture=unexpected", "method=1 query=1 escaped_path=0 route=1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := nativeReviewProvider{protocol: piReviewProtocol, limit: 2}
			response := httptest.NewRecorder()
			provider.ServeHTTP(response, httptest.NewRequest(tc.method, tc.path, nil))
			if response.Code != http.StatusNotFound || strings.TrimSpace(response.Body.String()) != "fixture request refused" || provider.requests.Load() != 0 || provider.refused.Load() != 1 || provider.routing.String() != tc.want {
				t.Fatalf("status=%d body=%q counted=%d refused=%d diagnostics=%s", response.Code, response.Body.String(), provider.requests.Load(), provider.refused.Load(), provider.routing.String())
			}
		})
	}
}

func TestNativeReviewDeadlineFixture057(t *testing.T) {
	calls := 0
	provider := nativeReviewProvider{protocol: piReviewProtocol, limit: 1, holdModel: func(*http.Request) { calls++ }}
	const valid = `{"stream":true,"messages":[{"role":"user","content":"fixture"}],"tools":[{"function":{"name":"submit_chorus_result"}}]}`
	for _, tc := range []struct {
		key          string
		status, want int
	}{{"foreign", http.StatusForbidden, 0}, {nativeReviewFixtureKey, http.StatusTooManyRequests, 0}} {
		r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(valid))
		r.Header.Set("Authorization", "Bearer "+tc.key)
		w := httptest.NewRecorder()
		provider.ServeHTTP(w, r)
		if w.Code != tc.status || calls != tc.want {
			t.Fatalf("inadmissible request reached the held response: code=%d calls=%d", w.Code, calls)
		}
	}
	provider = nativeReviewProvider{protocol: piReviewProtocol, limit: 1, holdModel: func(*http.Request) { calls++ }}
	r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(valid))
	r.Header.Set("Authorization", "Bearer "+nativeReviewFixtureKey)
	w := httptest.NewRecorder()
	provider.ServeHTTP(w, r)
	if calls != 1 || provider.model.Load() != 1 || provider.refused.Load() != 0 || w.Body.Len() != 0 {
		t.Fatal("hold did not suppress the response for exactly one admitted request")
	}
}

func TestNativeReviewFaultProtocol057(t *testing.T) {
	for _, tc := range []struct {
		protocol           nativeReviewProtocol
		path, header, key  string
		tool, continuation string
	}{
		{piReviewProtocol, "/v1/chat/completions", "Authorization", "Bearer " + nativeReviewFixtureKey, `{"function":{"name":"submit_chorus_result"}}`, `{"role":"tool","tool_call_id":"toolu_review_fixture","content":"rejected"}`},
		{claudeReviewProtocol, "/v1/messages?beta=true", "X-Api-Key", nativeReviewFixtureKey, `{"name":"mcp__chorus__submit_chorus_result"}`, `{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_review_fixture","is_error":true}]}`},
	} {
		phase := "missing"
		provider := &nativeReviewProvider{protocol: tc.protocol, limit: 4, resultFault: func() string { return phase }}
		request := func(messages string) *httptest.ResponseRecorder {
			body := fmt.Sprintf(`{"stream":true,"tools":[%s],"messages":[%s]}`, tc.tool, messages)
			r := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(body))
			r.Header.Set(tc.header, tc.key)
			w := httptest.NewRecorder()
			provider.ServeHTTP(w, r)
			return w
		}
		const user = `{"role":"user","content":"fixture"}`
		if w := request(user); w.Code != 200 || !strings.Contains(w.Body.String(), "fixture complete") || strings.Contains(w.Body.String(), fixtureToolID) {
			t.Fatal("missing case emitted a submission tool call")
		}
		phase = "malformed"
		if w := request(user); w.Code != 200 || !strings.Contains(w.Body.String(), "fixture-invalid") || !strings.Contains(w.Body.String(), fixtureToolID) {
			t.Fatal("malformed case did not emit the exact invalid tool call")
		}
		if w := request(user + "," + tc.continuation); w.Code != 200 || !strings.Contains(w.Body.String(), "fixture complete") || provider.model.Load() != 3 || provider.missing.Load() != 1 || provider.malformed.Load() != 2 {
			t.Fatal("malformed case did not accept only its designated continuation")
		}
	}
}

func TestNativeReviewProtocol057(t *testing.T) {
	for _, tc := range []struct {
		name                string
		protocol            nativeReviewProtocol
		path, header, value string
		tool, first, second string
	}{
		{"pi", piReviewProtocol, "/v1/chat/completions", "Authorization", "Bearer " + nativeReviewFixtureKey, `{"function":{"name":"submit_chorus_result"}}`, `{"role":"user","content":"fixture request"}`, `{"role":"tool","tool_call_id":"toolu_review_fixture","content":"submitted"}`},
		{"claude", claudeReviewProtocol, "/v1/messages", "X-Api-Key", nativeReviewFixtureKey, `{"name":"mcp__chorus__submit_chorus_result"}`, `{"role":"user","content":"fixture request"}`, `{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_review_fixture"}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := nativeReviewProvider{protocol: tc.protocol, limit: 4}
			post := func(path, header, body string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
				r.Header.Set(tc.header, header)
				w := httptest.NewRecorder()
				provider.ServeHTTP(w, r)
				return w
			}
			wire := func(stream bool, tool, messages string) string {
				return fmt.Sprintf(`{"stream":%t,"tools":[%s],"messages":[%s]}`, stream, tool, messages)
			}
			first := wire(true, tc.tool, tc.first)
			firstPath := tc.path
			if tc.protocol == claudeReviewProtocol {
				firstPath += "?beta=true"
				for _, path := range []string{tc.path + "?beta=false", tc.path + "?beta=true&beta=true", tc.path + "?beta=%74rue", tc.path + "?beta=true&foreign=1", "/elsewhere?beta=true"} {
					if got := post(path, tc.value, first); got.Code != http.StatusNotFound || provider.requests.Load() != 0 {
						t.Fatalf("unexpected Claude query admitted: %d", got.Code)
					}
				}
				if provider.refused.Load() != 5 || provider.routing.query.Load() != 5 {
					t.Fatal("foreign queries were not counted before admission")
				}
				provider = nativeReviewProvider{protocol: tc.protocol, limit: 4}
			}
			got := post(firstPath, tc.value, first)
			body := got.Body.String()
			if got.Code != http.StatusOK || got.Header().Get("Content-Type") != "text/event-stream" || !strings.Contains(body, `\"findings\":[]`) || !strings.Contains(body, fixtureToolID) {
				t.Fatalf("missing exact submission turn: %d %s", got.Code, body)
			}
			if got := post(tc.path, tc.value, wire(true, tc.tool, tc.first+","+tc.second)); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), "fixture complete") {
				t.Fatalf("wrong post-submission turn: %d %s", got.Code, got.Body)
			}
			if got := post(tc.path, "foreign", first); got.Code != http.StatusForbidden || strings.Contains(got.Body.String(), "foreign") {
				t.Fatalf("wrong fixture header refusal: %d %s", got.Code, got.Body)
			}
			if got := post(tc.path, tc.value, wire(true, tc.tool+`,{"name":"foreign_tool"}`, tc.first)); got.Code != http.StatusBadRequest {
				t.Fatalf("foreign tool accepted: %d %s", got.Code, got.Body)
			}
			if got := post(tc.path, tc.value, first); got.Code != http.StatusTooManyRequests || provider.model.Load() != 2 || provider.refused.Load() != 3 {
				t.Fatalf("fixture ceiling or independent counts failed: %d model=%d refused=%d", got.Code, provider.model.Load(), provider.refused.Load())
			}
			if tc.protocol == claudeReviewProtocol {
				provider = nativeReviewProvider{protocol: tc.protocol, limit: 2}
				if got := post(tc.path+"/count_tokens?beta=true", tc.value, wire(false, tc.tool, tc.first)); got.Code != http.StatusOK || provider.aux.Load() != 1 || provider.model.Load() != 0 {
					t.Fatalf("Claude auxiliary step was not bounded and counted: %d %s", got.Code, got.Body)
				}
				if got := post(tc.path, tc.value, wire(false, tc.tool, tc.first)); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), nativeReviewFixtureBody) || provider.model.Load() != 1 {
					t.Fatalf("Claude fixed JSON submission absent: %d %s", got.Code, got.Body)
				}
			}
		})
	}
}
