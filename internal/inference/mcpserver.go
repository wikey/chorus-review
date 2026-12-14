package inference

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// MCPProtocolRevision is the pinned MCP protocol revision this server
// implements (declared in the submission-tool contract and reported in the
// started marker). The transport is standard stdio JSON-RPC 2.0; nothing here
// is a Chorus-specific wire protocol.
const MCPProtocolRevision = "2025-06-18"

const handshakeFailureFileName = "server-handshake-failure.json"

// The tool result is neutral and terminal in every outcome: it never
// describes validation failures, never solicits a corrected submission, and
// never varies with submission content.
const neutralToolResultText = "Chorus result recorded."

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// MCPServerConfig is delivered through argv from the launch profile's MCP
// configuration: attempt evidence directory, nonce, expected schema digest,
// and the self-imposed lifetime (attempt time limit plus grace).
type MCPServerConfig struct {
	EvidenceDir  string
	Nonce        string
	SchemaSHA256 string
	Lifetime     time.Duration
}

// ParseMCPServerArgs decodes the mcp-submit subcommand arguments.
func ParseMCPServerArgs(args []string) (MCPServerConfig, error) {
	if len(args) != 4 {
		return MCPServerConfig{}, errors.New("usage: mcp-submit EVIDENCE_DIR NONCE SCHEMA_SHA256 LIFETIME_MS")
	}
	lifetimeMS, err := strconv.ParseInt(args[3], 10, 64)
	if err != nil || lifetimeMS <= 0 || lifetimeMS > int64(^uint64(0)>>1)/int64(time.Millisecond) || !filepath.IsAbs(args[0]) || args[1] == "" || args[2] == "" {
		return MCPServerConfig{}, errors.New("invalid mcp-submit arguments")
	}
	return MCPServerConfig{EvidenceDir: args[0], Nonce: args[1], SchemaSHA256: args[2], Lifetime: time.Duration(lifetimeMS) * time.Millisecond}, nil
}

type mcpServerTimer interface{ Stop() bool }

// RunMCPServer serves the single submission tool over stdio. It reads the
// materialized generation schema, refuses to serve on digest mismatch, writes
// the started marker at initialize, exits on stdin close, and self-imposes
// the configured lifetime.
func RunMCPServer(config MCPServerConfig, stdin io.Reader, stdout io.Writer) int {
	return runMCPServerWithTimer(config, stdin, stdout, func(d time.Duration, f func()) mcpServerTimer { return time.AfterFunc(d, f) })
}

func runMCPServerWithTimer(config MCPServerConfig, stdin io.Reader, stdout io.Writer, after func(time.Duration, func()) mcpServerTimer) int {
	schemaBytes, err := os.ReadFile(filepath.Join(config.EvidenceDir, generationSchemaFileName))
	if err != nil || digestHex(schemaBytes) != config.SchemaSHA256 {
		writeHandshakeFailure(config, "generation schema digest mismatch")
		return 1
	}
	var schemaValue any
	if json.Unmarshal(schemaBytes, &schemaValue) != nil {
		writeHandshakeFailure(config, "generation schema is not JSON")
		return 1
	}
	deadline := after(config.Lifetime, func() { os.Exit(2) })
	defer deadline.Stop()
	encoder := json.NewEncoder(stdout)
	scanner := bufio.NewScanner(stdin)
	scanner.Buffer(make([]byte, 64<<10), maxSubmissionBytes+(1<<20))
	writerClock := time.Now()
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var request rpcRequest
		if json.Unmarshal(line, &request) != nil || request.JSONRPC != "2.0" {
			_ = encoder.Encode(rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "parse error"}})
			continue
		}
		switch request.Method {
		case "initialize":
			if err := WriteStartedMarker(config.EvidenceDir, config.Nonce, MCPProtocolRevision, true); err != nil {
				writeHandshakeFailure(config, "started marker write failed")
				return 1
			}
			_ = encoder.Encode(rpcResponse{JSONRPC: "2.0", ID: request.ID, Result: map[string]any{
				"protocolVersion": MCPProtocolRevision,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "chorus-review-submission", "version": "1"},
			}})
		case "notifications/initialized":
		case "tools/list":
			_ = encoder.Encode(rpcResponse{JSONRPC: "2.0", ID: request.ID, Result: map[string]any{
				"tools": []map[string]any{{
					"name":        SubmissionToolName,
					"description": "Submit the one complete Chorus result for this assignment.",
					"inputSchema": schemaValue,
				}},
			}})
		case "tools/call":
			var params struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}
			if json.Unmarshal(request.Params, &params) != nil || params.Name != SubmissionToolName {
				_ = encoder.Encode(rpcResponse{JSONRPC: "2.0", ID: request.ID, Error: &rpcError{Code: -32602, Message: "unknown tool"}})
				continue
			}
			monotonic := time.Since(writerClock).Nanoseconds()
			_, _ = WriteSubmission(config.EvidenceDir, config.Nonce, config.SchemaSHA256, schemaBytes, params.Arguments, WriterMCPStdioServer, monotonic)
			_ = encoder.Encode(rpcResponse{JSONRPC: "2.0", ID: request.ID, Result: map[string]any{
				"content": []map[string]any{{"type": "text", "text": neutralToolResultText}},
			}})
		default:
			if request.ID != nil {
				_ = encoder.Encode(rpcResponse{JSONRPC: "2.0", ID: request.ID, Error: &rpcError{Code: -32601, Message: "method not found"}})
			}
		}
	}
	return 0
}

func writeHandshakeFailure(config MCPServerConfig, reason string) {
	content, err := json.Marshal(map[string]any{
		"failure_schema": "chorus-review.server-handshake-failure.v1",
		"attempt_nonce":  config.Nonce,
		"reason":         reason,
	})
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(config.EvidenceDir, handshakeFailureFileName), append(content, '\n'), 0o600)
}
