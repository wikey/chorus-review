package catalog

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

type intakeReadError struct{ data string }

func (r intakeReadError) Read(p []byte) (int, error) { return copy(p, r.data), io.ErrUnexpectedEOF }

func TestPresentedSourceAdmissionBudget(t *testing.T) {
	file := func(ref, path string) SourceItemV2 {
		return SourceItemV2{SourceRef: ref, File: path, ArtifactRole: "plan"}
	}
	blob := func(ref string) SourceItemV2 {
		return SourceItemV2{SourceRef: ref, BlobRef: "object", ArtifactRole: "plan"}
	}
	bundle := func(s ...SourceItemV2) ReviewBundleV1 { return ReviewBundleV1{SourceBaseDir: "/inputs", Sources: s} }
	large := bytes.Repeat([]byte{'x'}, MaxPresentedSourceBytes)
	ledgerFor := func(data map[string][]byte, opened *[]string) *captureLedger {
		return newCaptureLedger(func(path string) (captureFile, error) {
			*opened = append(*opened, filepath.Base(path))
			raw, ok := data[filepath.Base(path)]
			if !ok {
				return nil, os.ErrNotExist
			}
			return &captureTestFile{Reader: bytes.NewReader(raw), info: captureTestInfo{mode: 0600}}, nil
		})
	}
	t.Run("mixed exact total counts a cached alias and repeated blob", func(t *testing.T) {
		var opened []string
		var limits []int64
		l := ledgerFor(map[string][]byte{"shared": large, "empty": {}}, &opened)
		got, err := materializeReviewBundle(bundle(file("S1", "shared"), blob("b"), file("c", "shared"), blob("d"), file("empty", "empty"), file("fault", "missing")), l, func(_ string, n int64) ([]byte, store.ContentRef, error) {
			limits = append(limits, n)
			return large, store.ContentRef{ByteLength: 1 << 60}, nil
		})
		if err != nil || len(got) != 6 || !reflect.DeepEqual(opened, []string{"shared", "empty", "missing"}) || !reflect.DeepEqual(limits, []int64{MaxPresentedSourceBytes, MaxPresentedSourceBytes}) {
			t.Fatalf("selection: err=%v opens=%v limits=%v", err, opened, limits)
		}
		for _, s := range got[:4] {
			if !bytes.Equal(s.Content, large) {
				t.Fatal("materialized bytes differ")
			}
		}
		if got[0].RequestAlias != "_S1" || got[4].Content == nil || len(got[4].Content) != 0 || got[5].UnavailableError == "" {
			t.Fatalf("alias/empty/fault changed: %s %#v %#v", got[0].RequestAlias, got[4], got[5])
		}
	})
	t.Run("64 selected entries at decode", func(t *testing.T) {
		data := []byte("review_bundle_version: 1\nsource_base_dir: /inputs\nsources:\n")
		for i := range MaxPresentedSources {
			data = fmt.Appendf(data, "  - {source_ref: s%d, artifact_role: plan, file: empty}\n", i)
		}
		b, err := DecodeReviewBundleV1(data)
		if err != nil {
			t.Fatal(err)
		}
		var opened []string
		got, err := materializeReviewBundle(b, ledgerFor(map[string][]byte{"empty": {}}, &opened), nil)
		if err != nil || len(got) != MaxPresentedSources || !reflect.DeepEqual(opened, []string{"empty"}) {
			t.Fatalf("64 entries: %d %v %v", len(got), opened, err)
		}
		if _, err = DecodeReviewBundleV1(append(data, []byte("  - {source_ref: extra, artifact_role: plan, file: unopened}\n")...)); err == nil {
			t.Fatal("accepted count plus one")
		}
	})
	t.Run("remaining allowance and stop on cache hit", func(t *testing.T) {
		var opened []string
		l := ledgerFor(map[string][]byte{"shared": large, "almost": large[:len(large)-2]}, &opened)
		if _, _, err := l.capture("/inputs/shared", "", capturePrompt); err != nil {
			t.Fatal(err)
		}
		_, err := materializeReviewBundle(bundle(file("earlier-unavailable", "missing"), file("a", "shared"), blob("b"), blob("c"), file("d", "almost"), file("cached", "shared"), blob("later")), l, func(ref string, n int64) ([]byte, store.ContentRef, error) {
			if n != MaxPresentedSourceBytes {
				t.Fatalf("unexpected blob resolution %s %d", ref, n)
			}
			return large, store.ContentRef{}, nil
		})
		var policy *SourcePolicyError
		if !errors.As(err, &policy) || policy.kind != "aggregate" || policy.allowance != 2 || policy.entry != `entry 6 "cached"` || policy.unavailableCount != 1 || !reflect.DeepEqual(opened, []string{"shared", "missing", "almost"}) {
			t.Fatalf("err=%v opens=%v", err, opened)
		}
	})
	t.Run("fresh file reads only the remaining allowance plus one", func(t *testing.T) {
		r := bytes.NewReader([]byte("extended"))
		calls := 0
		l := newCaptureLedger(func(string) (captureFile, error) {
			calls++
			return &captureTestFile{Reader: r, info: captureTestInfo{mode: 0600, size: 2}}, nil
		})
		_, err := materializeReviewBundle(bundle(blob("a"), blob("b"), blob("c"), blob("d"), file("excess", "file"), file("later", "never")), l, func(_ string, _ int64) ([]byte, store.ContentRef, error) {
			if calls != 0 {
				t.Fatal("late resolve")
			}
			return large, store.ContentRef{}, nil
		})
		var policy *SourcePolicyError
		if !errors.As(err, &policy) || policy.allowance != 0 || len("extended")-r.Len() != 1 || calls != 1 {
			t.Fatalf("err=%v read=%d opens=%d", err, len("extended")-r.Len(), calls)
		}
	})
	t.Run("read bytes plus error", func(t *testing.T) {
		for _, tc := range []struct {
			data   string
			excess bool
		}{{"x", true}, {"", false}} {
			l := newCaptureLedger(func(string) (captureFile, error) {
				return &captureTestFile{Reader: intakeReadError{tc.data}, info: captureTestInfo{mode: 0600}}, nil
			})
			_, _, err := l.captureWithLimit("/inputs/file", "", capturePresentedSource, 0, true)
			if tc.excess {
				if !errors.Is(err, ErrConfigurationInputOversized) || len(l.entries) != 0 {
					t.Fatalf("excess result=%v, cached=%d", err, len(l.entries))
				}
			} else if !errors.Is(err, ErrConfigurationInputRead) {
				t.Fatalf("in-bound error=%v", err)
			}
		}
	})
	t.Run("sparse file cannot evade logical limit", func(t *testing.T) {
		name := filepath.Join(t.TempDir(), "sparse")
		f, err := os.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		err = f.Truncate(MaxPresentedSourceBytes + 1)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			t.Fatal(err)
		}
		_, err = materializeReviewBundle(bundle(file("sparse", name)), newCaptureLedger(defaultCaptureOpen), nil)
		var policy *SourcePolicyError
		if !errors.As(err, &policy) || policy.kind != "per_source_file" || policy.allowance != MaxPresentedSourceBytes {
			t.Fatalf("sparse refusal=%v", err)
		}
	})
}
