package run

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/inference"
)

const nativeReviewAckBatchRoot = "/Users/some/Chorus057-T012-batch-07"
const nativeReviewAckLatch = "submission-ack-held"

type nativeReviewAckWriter struct {
	out  io.Writer
	hold func() bool
}

func (w nativeReviewAckWriter) Write(data []byte) (int, error) {
	var response struct {
		Version string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Result  struct {
			Content []struct{ Type, Text string } `json:"content"`
		} `json:"result"`
	}
	if len(data) <= 1024 && json.Unmarshal(data, &response) == nil && response.Version == "2.0" && len(response.ID) != 0 && string(response.ID) != "null" && len(response.Result.Content) == 1 {
		item := response.Result.Content[0]
		if item.Type == "text" && item.Text == "Chorus result recorded." && w.hold() {
			return len(data), nil
		}
	}
	return w.out.Write(data)
}

// Only the test executable can hold an acknowledgment. Its normal server
// keeps the actual tool admission and record writer. No contents are exported.
func nativeReviewAcknowledgmentWriter(config inference.MCPServerConfig, out io.Writer) io.Writer {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" || os.Geteuid() == 0 || !nativeReviewPrivatePath(config.EvidenceDir) {
		return out
	}
	relative, err := filepath.Rel(nativeReviewAckBatchRoot, config.EvidenceDir)
	if err != nil {
		return out
	}
	parts := strings.Split(relative, string(filepath.Separator))
	if len(parts) != 6 || !strings.HasPrefix(parts[0], "pf-cell.") || parts[1] != "storage" || parts[3] != "attempts" || parts[4] != "attempt-"+config.Nonce || parts[5] != "evidence" {
		return out
	}
	root := filepath.Join(nativeReviewAckBatchRoot, parts[0])
	physical, err := filepath.EvalSymlinks(config.EvidenceDir)
	if err != nil || physical != config.EvidenceDir {
		return out
	}
	return nativeReviewAckWriter{out: out, hold: func() bool {
		admitted, err := inference.ReadRecord(config.EvidenceDir, config.Nonce, config.SchemaSHA256)
		if err != nil || admitted.AdmissionResult != inference.AdmissionAccepted || admitted.DuplicateCount != 0 || string(bytes.TrimSpace(admitted.Content)) != nativeReviewFixtureBody {
			return false
		}
		if err := os.Mkdir(filepath.Join(root, nativeReviewAckLatch), 0700); err != nil {
			return false
		}
		// The fixture withholds the acknowledgment, not the result. The
		// stock server's lifetime and the attempt owner still bound this
		// helper, even if the driver never sees the latch.
		time.Sleep(time.Duration(nativeReviewExecutionMS+nativeReviewGraceMS) * time.Millisecond)
		return true
	}}
}

func TestNativeReviewAckGate057(t *testing.T) {
	const handshake = `{"jsonrpc":"2.0","id":1,"result":{"capabilities":{}}}`
	const ack = `{"jsonrpc":"2.0","id":2,"result":{"content":[{"type":"text","text":"Chorus result recorded."}]}}`
	for _, enabled := range []bool{false, true} {
		var out bytes.Buffer
		called := 0
		writer := nativeReviewAckWriter{out: &out, hold: func() bool { called++; return enabled }}
		for _, body := range []string{handshake, ack} {
			if count, err := writer.Write([]byte(body)); err != nil || count != len(body) {
				t.Fatalf("test writer returned %d, %v", count, err)
			}
		}
		want := handshake
		if !enabled {
			want += ack
		}
		if out.String() != want || called != 1 {
			t.Fatalf("held writer changed a non-acknowledgment or failed to isolate the ack: calls=%d", called)
		}
	}
}
