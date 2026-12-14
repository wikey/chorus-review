package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestLiveListenUsesAdmittedLogWhenStoredStateIsAbsent(t *testing.T) {
	root := t.TempDir()
	selection := contrastoSelection(t, root, buildFixture(t), nil, "")
	selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
	initial, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil {
		t.Fatal(err)
	}
	baseline, _, err := Listen(*initial.Run, "json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Lstat(filepath.Join(*initial.Run, "state.yaml")); !os.IsNotExist(err) {
		t.Fatalf("run created obsolete state cache: %v", err)
	}
	actual, _, err := Listen(*initial.Run, "json")
	if err != nil || !bytes.Equal(actual, baseline) {
		t.Fatalf("live listen still depends on stored state: %v\nbaseline=%s\nactual=%s", err, baseline, actual)
	}
}

func TestLiveListenRefusesDamagedLogEvenWithStoredState(t *testing.T) {
	root := t.TempDir()
	selection := contrastoSelection(t, root, buildFixture(t), nil, "")
	selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
	initial, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil {
		t.Fatal(err)
	}
	reader, _, err := store.OpenReader(*initial.Run)
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := reader.ReadRunLogV2(*initial.Run)
	if err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(*initial.Run, store.RunLogV2Name)
	file, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = file.WriteString("{incomplete"); err != nil {
		t.Fatal(err)
	}
	if err = file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err = Listen(*initial.Run, "json"); err == nil || !strings.Contains(err.Error(), "sequence") || !strings.Contains(err.Error(), strconv.Itoa(len(admitted.Entries)+1)) {
		t.Fatalf("damaged log was ignored or sequence absent: %v", err)
	}
}
