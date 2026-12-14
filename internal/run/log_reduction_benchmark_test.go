package run

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// BenchmarkReduceLongestRecorded046Log measures reduction, not disk or JSON
// admission. The corpus is the 318-entry terminal run captured at T058.
func BenchmarkReduceLongestRecorded046Log(b *testing.B) {
	path := os.Getenv("SPEC046_T044_CORPUS")
	if path == "" {
		b.Skip("set SPEC046_T044_CORPUS to the selected T058 capture")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(data)); got != "30a711a569176847d63d87786a57661de9270726e4fbfa77ccf94f73aaaebdb0" {
		b.Fatalf("different recorded corpus: %s", got)
	}
	var capture struct {
		LogBytes string
		Entries  []json.RawMessage
	}
	if err := json.Unmarshal(data, &capture); err != nil {
		b.Fatal(err)
	}
	wire, err := base64.StdEncoding.DecodeString(capture.LogBytes)
	if err != nil {
		b.Fatal(err)
	}
	admitted, err := store.DecodeRunLogV2Bytes(wire)
	if err != nil || admitted.FirstUnreadable != nil || len(admitted.Entries) != 318 || len(capture.Entries) != 318 {
		b.Fatalf("selected corpus mismatch: entries=%d recorded=%d damage=%v err=%v", len(admitted.Entries), len(capture.Entries), admitted.FirstUnreadable, err)
	}
	baseline, err := ReduceRunLog(admitted.Entries)
	if err != nil || baseline.Status != "terminal" || baseline.LastSequence != 318 {
		b.Fatalf("corpus reduction mismatch: status=%s seq=%d err=%v", baseline.Status, baseline.LastSequence, err)
	}
	b.SetBytes(int64(len(wire)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		result, err := ReduceRunLog(admitted.Entries)
		if err != nil || result.Status != "terminal" || result.LastSequence != 318 {
			b.Fatalf("reduction %d: %v, status=%s, seq=%d", i, err, result.Status, result.LastSequence)
		}
	}
}
