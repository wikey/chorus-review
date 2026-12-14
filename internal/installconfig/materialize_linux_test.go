//go:build linux

package installconfig

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestMaterializeFreshRepeatAndPartial(t *testing.T) {
	input := validInput(t)
	input.DestinationRoot = filepath.Join(filepath.Dir(input.DestinationRoot), "absent", "nested", "configuration")
	plan, err := prepareInventory(input)
	if err != nil {
		t.Fatal(err)
	}
	result, err := Materialize(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	assertInventoryMatchesPlan(t, result, plan)
	assertStatuses(t, result, 0, StatusCreated, StatusCreated)
	assertExactInstalledAndResult(t, input, result)
	assertInstalledBytes(t, input.DestinationRoot, plan)
	assertNoTemporaryFiles(t, input.DestinationRoot)
	assertDirectoryModes(t, input.DestinationRoot)
	assertDirectoryMode(t, filepath.Dir(input.DestinationRoot))
	assertDirectoryMode(t, filepath.Dir(filepath.Dir(input.DestinationRoot)))
	freshResult := result

	edits := map[string][]byte{
		"config.yaml":                        []byte("user-edited configuration\n"),
		"profiles.yaml":                      []byte("user-edited profiles\n"),
		"prompts/plan-review-aria-v1.1.0.md": []byte("user-edited review prompt\n"),
	}
	before := map[string]regularFileSnapshot{}
	for destination, changed := range edits {
		name := filepath.Join(input.DestinationRoot, filepath.FromSlash(destination))
		if err := os.WriteFile(name, changed, 0600); err != nil {
			t.Fatal(err)
		}
		before[destination] = regularSnapshot(t, name)
	}
	result, err = Materialize(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	assertStatuses(t, result, 0, StatusPreserved, StatusPreserved)
	for destination, changed := range edits {
		name := filepath.Join(input.DestinationRoot, filepath.FromSlash(destination))
		if after := regularSnapshot(t, name); after != before[destination] {
			t.Fatalf("repeat changed edited regular file %s: before=%#v after=%#v", destination, before[destination], after)
		}
		if got, readErr := os.ReadFile(name); readErr != nil || !bytes.Equal(got, changed) {
			t.Fatalf("repeat changed edited bytes %s: %q %v", destination, got, readErr)
		}
	}

	concurrent := make([]Result, 2)
	concurrentErrs := make([]error, 2)
	var group sync.WaitGroup
	for index := range concurrent {
		group.Add(1)
		go func(index int) {
			defer group.Done()
			concurrent[index], concurrentErrs[index] = Materialize(context.Background(), input)
		}(index)
	}
	group.Wait()
	for index, concurrentErr := range concurrentErrs {
		if concurrentErr != nil {
			t.Fatal(concurrentErr)
		}
		assertStatuses(t, concurrent[index], 0, StatusPreserved, StatusPreserved)
	}
	for destination, changed := range edits {
		name := filepath.Join(input.DestinationRoot, filepath.FromSlash(destination))
		if after := regularSnapshot(t, name); after != before[destination] {
			t.Fatalf("concurrent repeat changed edited regular file %s: before=%#v after=%#v", destination, before[destination], after)
		}
		if got, readErr := os.ReadFile(name); readErr != nil || !bytes.Equal(got, changed) {
			t.Fatalf("concurrent repeat changed edited bytes %s: %q %v", destination, got, readErr)
		}
	}

	missing := filepath.Join(input.DestinationRoot, "focuses.yaml")
	if err := os.Remove(missing); err != nil {
		t.Fatal(err)
	}
	result, err = Materialize(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	for index, entry := range result.Entries {
		want := StatusPreserved
		if entry.DestinationPath == "focuses.yaml" {
			want = StatusCreated
		}
		assertEntry(t, entry, want, false)
		if index > 0 && result.Entries[index-1].DestinationPath >= entry.DestinationPath {
			t.Fatal("result order changed")
		}
	}
	for destination, snapshot := range before {
		if after := regularSnapshot(t, filepath.Join(input.DestinationRoot, filepath.FromSlash(destination))); after != snapshot {
			t.Fatalf("partial retry changed edited regular file %s: before=%#v after=%#v", destination, snapshot, after)
		}
	}
	assertNoTemporaryFiles(t, input.DestinationRoot)

	second := input
	second.DestinationRoot = filepath.Join(filepath.Dir(input.DestinationRoot), "other-configuration")
	secondResult, err := Materialize(context.Background(), second)
	if err != nil {
		t.Fatal(err)
	}
	assertStatuses(t, secondResult, 0, StatusCreated, StatusCreated)
	assertExactInstalledAndResult(t, second, secondResult)
	if len(secondResult.Entries) != len(freshResult.Entries) {
		t.Fatalf("second root entries=%d want=%d", len(secondResult.Entries), len(freshResult.Entries))
	}
	for index := range freshResult.Entries {
		if secondResult.Entries[index].DestinationPath != freshResult.Entries[index].DestinationPath || secondResult.Entries[index].ContentRef != freshResult.Entries[index].ContentRef {
			t.Fatalf("second root entry %d differs: first=%#v second=%#v", index, freshResult.Entries[index], secondResult.Entries[index])
		}
	}
}

func TestMaterializePreservesMultiplyLinkedRegularWithoutOpeningFinal(t *testing.T) {
	input := validInput(t)
	if _, err := Materialize(context.Background(), input); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(input.DestinationRoot, "config.yaml")
	outside := filepath.Join(t.TempDir(), "outside-link")
	if err := os.Link(configPath, outside); err != nil {
		t.Fatal(err)
	}
	before := regularSnapshot(t, configPath)
	beforeBytes, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var opened []linuxOpenCall
	fixture := linuxTestFixture{openat: func(call linuxOpenCall) (int, error) {
		opened = append(opened, call)
		return unix.Openat(call.dirfd, call.name, call.flags, call.mode)
	}}
	result, err := runLinuxFixture(context.Background(), input, fixture)
	if err != nil {
		t.Fatal(err)
	}
	assertStatuses(t, result, 0, StatusPreserved, StatusPreserved)
	rootOpens := 0
	for _, call := range opened {
		if call.name == "/" {
			rootOpens++
		}
		if call.name != "/" && (strings.Contains(call.name, "/") || call.name == "." || call.name == "..") {
			t.Fatalf("non-component descriptor traversal: %#v", call)
		}
		if call.flags&unix.O_DIRECTORY == 0 {
			t.Fatalf("existing final was opened: %#v", call)
		}
	}
	if rootOpens != 1 {
		t.Fatalf("trusted root opens=%d want=1", rootOpens)
	}
	after := regularSnapshot(t, configPath)
	outsideAfter := regularSnapshot(t, outside)
	if before != after || after != outsideAfter || after.nlink < 2 {
		t.Fatalf("hard-linked regular changed: before=%#v final=%#v outside=%#v", before, after, outsideAfter)
	}
	afterBytes, err := os.ReadFile(outside)
	if err != nil || !bytes.Equal(afterBytes, beforeBytes) {
		t.Fatalf("hard-linked regular bytes changed: %v", err)
	}
}

func TestLinuxPublicationUsesDescriptorRelativeNoReplace(t *testing.T) {
	input := validInput(t)
	input.DestinationRoot = filepath.Join(filepath.Dir(input.DestinationRoot), "descriptor", "nested", "configuration")
	var calls []linuxRenameCall
	var opens []linuxOpenCall
	temporaryChecks := 0
	fixture := linuxTestFixture{phase: func(phase linuxPhase, _ string, fd int) error {
		if phase != phaseBeforeRename {
			return nil
		}
		var stat unix.Stat_t
		if err := unix.Fstat(fd, &stat); err != nil {
			return err
		}
		if stat.Mode&0777 != 0600 || stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Nlink != 1 {
			return errors.New("private temporary mode or identity mismatch")
		}
		temporaryChecks++
		return nil
	}, openat: func(call linuxOpenCall) (int, error) {
		opens = append(opens, call)
		return unix.Openat(call.dirfd, call.name, call.flags, call.mode)
	}, renameNoReplace: func(call linuxRenameCall) error {
		calls = append(calls, call)
		return unix.Renameat2(call.oldDirFD, call.oldName, call.newDirFD, call.newName, call.flags)
	}}
	result, err := runLinuxFixture(context.Background(), input, fixture)
	if err != nil {
		t.Fatal(err)
	}
	assertStatuses(t, result, 0, StatusCreated, StatusCreated)
	if len(calls) != len(expectedDestinations) {
		t.Fatalf("rename calls=%d want=%d", len(calls), len(expectedDestinations))
	}
	for index, call := range calls {
		if call.oldDirFD != call.newDirFD || call.flags != unix.RENAME_NOREPLACE || !strings.HasPrefix(call.oldName, temporaryPrefix) || strings.Contains(call.oldName, "/") || strings.Contains(call.newName, "/") || call.newName != filepath.Base(expectedDestinations[index]) || call.destination != expectedDestinations[index] {
			t.Fatalf("rename call %d violates descriptor-relative no-replace contract: %#v", index, call)
		}
	}
	rootOpens, temporaryOpens := 0, 0
	for _, call := range opens {
		switch {
		case call.name == "/":
			rootOpens++
			if call.dirfd != unix.AT_FDCWD || call.flags != directoryOpenFlags || call.mode != 0 {
				t.Fatalf("trusted root open mismatch: %#v", call)
			}
		case call.flags&unix.O_CREAT != 0:
			temporaryOpens++
			if call.dirfd == unix.AT_FDCWD || call.flags != temporaryOpenFlags || call.mode != 0600 || !strings.HasPrefix(call.name, temporaryPrefix) || strings.Contains(call.name, "/") {
				t.Fatalf("temporary open mismatch: %#v", call)
			}
		default:
			if call.dirfd == unix.AT_FDCWD || call.flags != directoryOpenFlags || call.mode != 0 || strings.Contains(call.name, "/") {
				t.Fatalf("directory component open mismatch: %#v", call)
			}
		}
	}
	if rootOpens != 1 || temporaryOpens != len(expectedDestinations) || temporaryChecks != len(expectedDestinations) {
		t.Fatalf("root opens=%d temporary opens=%d custody checks=%d", rootOpens, temporaryOpens, temporaryChecks)
	}
}

func TestMaterializeReportsFinalNameConflictsAndContinues(t *testing.T) {
	tests := []struct {
		name     string
		observed ObservedType
		create   func(*testing.T, string, string)
	}{
		{name: "symlink", observed: ObservedSymlink, create: func(t *testing.T, target, outside string) {
			if err := os.WriteFile(outside, []byte("outside\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, target); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "directory", observed: ObservedDirectory, create: func(t *testing.T, target, _ string) {
			if err := os.Mkdir(target, 0700); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "special", observed: ObservedSpecial, create: func(t *testing.T, target, _ string) {
			if err := unix.Mkfifo(target, 0600); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := validInput(t)
			plan, planErr := prepareInventory(input)
			if planErr != nil {
				t.Fatal(planErr)
			}
			if err := os.MkdirAll(input.DestinationRoot, 0755); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(input.DestinationRoot, "config.yaml")
			outside := filepath.Join(t.TempDir(), "outside")
			test.create(t, target, outside)
			before, err := os.Lstat(target)
			if err != nil {
				t.Fatal(err)
			}
			result, err := Materialize(context.Background(), input)
			if err != nil {
				t.Fatal(err)
			}
			assertInventoryMatchesPlan(t, result, plan)
			assertEntry(t, result.Entries[0], StatusConflict, false)
			if result.Entries[0].ObservedType == nil || *result.Entries[0].ObservedType != test.observed {
				t.Fatalf("observed=%v want=%s", result.Entries[0].ObservedType, test.observed)
			}
			assertStatuses(t, result, 1, StatusCreated, StatusCreated)
			after, err := os.Lstat(target)
			if err != nil || !os.SameFile(before, after) {
				t.Fatalf("conflict object changed: %v", err)
			}
			if test.observed == ObservedSymlink {
				if got, err := os.ReadFile(outside); err != nil || string(got) != "outside\n" {
					t.Fatalf("symlink target changed: %q %v", got, err)
				}
			}
			assertNoTemporaryFiles(t, input.DestinationRoot)
		})
	}
}

func TestMaterializeRejectsRootAndParentObstaclesWithoutEscape(t *testing.T) {
	for _, kind := range []string{"symlink", "regular"} {
		t.Run("root-"+kind, func(t *testing.T) {
			input := validInput(t)
			base := t.TempDir()
			outside := t.TempDir()
			obstacle := filepath.Join(base, "obstacle")
			if kind == "symlink" {
				if err := os.Symlink(outside, obstacle); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(obstacle, []byte("obstacle"), 0600); err != nil {
				t.Fatal(err)
			}
			input.DestinationRoot = filepath.Join(obstacle, "configuration")
			result, err := Materialize(context.Background(), input)
			assertStopping(t, result, err, 0, false, nil)
			entries, readErr := os.ReadDir(outside)
			if readErr != nil || len(entries) != 0 {
				t.Fatalf("root obstacle escaped: entries=%v err=%v", entries, readErr)
			}
		})
	}

	for _, kind := range []string{"symlink", "regular"} {
		t.Run("parent-"+kind, func(t *testing.T) {
			input := validInput(t)
			outside := t.TempDir()
			if err := os.MkdirAll(input.DestinationRoot, 0755); err != nil {
				t.Fatal(err)
			}
			parent := filepath.Join(input.DestinationRoot, "prompts")
			if kind == "symlink" {
				if err := os.Symlink(outside, parent); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(parent, []byte("obstacle"), 0600); err != nil {
				t.Fatal(err)
			}
			result, err := Materialize(context.Background(), input)
			assertStopping(t, result, err, 4, false, nil)
			assertStatusRange(t, result, 0, 4, StatusCreated)
			entries, readErr := os.ReadDir(outside)
			if readErr != nil || len(entries) != 0 {
				t.Fatalf("parent obstacle escaped: entries=%v err=%v", entries, readErr)
			}
			assertNoTemporaryFiles(t, input.DestinationRoot)
		})
	}
}

func TestMaterializeRestatesRacedFinalName(t *testing.T) {
	tests := []struct {
		name     string
		status   Status
		observed ObservedType
		create   func(*testing.T, string)
	}{
		{name: "regular", status: StatusPreserved, observed: ObservedRegular, create: func(t *testing.T, name string) {
			if err := os.WriteFile(name, []byte("winner\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "symlink", status: StatusConflict, observed: ObservedSymlink, create: func(t *testing.T, name string) {
			if err := os.Symlink("absent-target", name); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := validInput(t)
			created := false
			var winner os.FileInfo
			fixture := linuxTestFixture{phase: func(phase linuxPhase, destination string, _ int) error {
				if phase == phaseBeforeRename && destination == "config.yaml" && !created {
					created = true
					name := filepath.Join(input.DestinationRoot, destination)
					test.create(t, name)
					winner, _ = os.Lstat(name)
				}
				return nil
			}}
			result, err := runLinuxFixture(context.Background(), input, fixture)
			if err != nil {
				t.Fatal(err)
			}
			assertEntry(t, result.Entries[0], test.status, false)
			if result.Entries[0].ObservedType == nil || *result.Entries[0].ObservedType != test.observed {
				t.Fatalf("observed=%v want=%s", result.Entries[0].ObservedType, test.observed)
			}
			assertStatuses(t, result, 1, StatusCreated, StatusCreated)
			after, statErr := os.Lstat(filepath.Join(input.DestinationRoot, "config.yaml"))
			if statErr != nil || winner == nil || !os.SameFile(winner, after) {
				t.Fatalf("raced winner was replaced: %v", statErr)
			}
			if test.observed == ObservedRegular {
				if data, readErr := os.ReadFile(filepath.Join(input.DestinationRoot, "config.yaml")); readErr != nil || string(data) != "winner\n" {
					t.Fatalf("raced winner bytes changed: %q %v", data, readErr)
				}
			}
			assertNoTemporaryFiles(t, input.DestinationRoot)
		})
	}
}

func TestMaterializeRestatesSameInodeEEXISTWinner(t *testing.T) {
	input := validInput(t)
	linked := false
	fixture := linuxTestFixture{renameNoReplace: func(call linuxRenameCall) error {
		if call.destination == "config.yaml" && !linked {
			linked = true
			if err := unix.Linkat(call.oldDirFD, call.oldName, call.newDirFD, call.newName, 0); err != nil {
				return err
			}
		}
		return unix.Renameat2(call.oldDirFD, call.oldName, call.newDirFD, call.newName, call.flags)
	}}
	result, err := runLinuxFixture(context.Background(), input, fixture)
	if err != nil {
		t.Fatal(err)
	}
	assertEntry(t, result.Entries[0], StatusPreserved, false)
	assertStatuses(t, result, 1, StatusCreated, StatusCreated)
	plan, _ := prepareInventory(input)
	assertInstalledBytes(t, input.DestinationRoot, plan)
	if snapshot := regularSnapshot(t, filepath.Join(input.DestinationRoot, "config.yaml")); snapshot.nlink != 1 {
		t.Fatalf("temporary hard link was not removed: %#v", snapshot)
	}
	assertNoTemporaryFiles(t, input.DestinationRoot)
}

func TestMaterializeConcurrentCreatorsNeverReplace(t *testing.T) {
	input := validInput(t)
	barrier := newRenameBarrier(2)
	winners := map[string]regularFileSnapshot{}
	var winnerMu sync.Mutex
	fixture := linuxTestFixture{phase: func(phase linuxPhase, destination string, _ int) error {
		if phase == phaseBeforeRename {
			barrier.wait(destination)
		}
		if phase == phaseAfterRename {
			snapshot := regularSnapshot(t, filepath.Join(input.DestinationRoot, filepath.FromSlash(destination)))
			winnerMu.Lock()
			winners[destination] = snapshot
			winnerMu.Unlock()
		}
		return nil
	}}
	results := make([]Result, 2)
	errs := make([]error, 2)
	var group sync.WaitGroup
	for index := range results {
		group.Add(1)
		go func(index int) {
			defer group.Done()
			results[index], errs[index] = runLinuxFixture(context.Background(), input, fixture)
		}(index)
	}
	group.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	for index := range expectedDestinations {
		statuses := []Status{results[0].Entries[index].Status, results[1].Entries[index].Status}
		slices.Sort(statuses)
		if !slices.Equal(statuses, []Status{StatusCreated, StatusPreserved}) {
			t.Fatalf("entry %d statuses=%v", index, statuses)
		}
	}
	plan, _ := prepareInventory(input)
	assertInstalledBytes(t, input.DestinationRoot, plan)
	if len(winners) != len(expectedDestinations) {
		t.Fatalf("captured winning inodes=%d", len(winners))
	}
	for destination, winner := range winners {
		if after := regularSnapshot(t, filepath.Join(input.DestinationRoot, filepath.FromSlash(destination))); after != winner {
			t.Fatalf("concurrent winner %s was replaced: before=%#v after=%#v", destination, winner, after)
		}
	}
	assertNoTemporaryFiles(t, input.DestinationRoot)
}

func TestTemporaryCustodyAndAmbiguousRenameEvidence(t *testing.T) {
	t.Run("moved before write is not followed or destructively cleaned", func(t *testing.T) {
		input := validInput(t)
		temporaryName := temporaryPrefix + "fixed"
		moved := filepath.Join(t.TempDir(), "moved-original")
		replacement := []byte("other creator\n")
		fixture := linuxTestFixture{
			temporaryName: func() (string, error) { return temporaryName, nil },
			phase: func(phase linuxPhase, destination string, _ int) error {
				if phase != phaseAfterTempOpen || destination != "config.yaml" {
					return nil
				}
				visible := filepath.Join(input.DestinationRoot, temporaryName)
				if err := os.Rename(visible, moved); err != nil {
					return err
				}
				return os.WriteFile(visible, replacement, 0600)
			},
		}
		result, err := runLinuxFixture(context.Background(), input, fixture)
		assertStopping(t, result, err, 0, false, nil)
		movedInfo, statErr := os.Stat(moved)
		if statErr != nil || movedInfo.Size() != 0 {
			t.Fatalf("moved attempt temporary received bytes: info=%v err=%v", movedInfo, statErr)
		}
		visible := filepath.Join(input.DestinationRoot, temporaryName)
		if data, readErr := os.ReadFile(visible); readErr != nil || !bytes.Equal(data, replacement) {
			t.Fatalf("another creator's replacement was altered: %q %v", data, readErr)
		}
		assertAbsent(t, filepath.Join(input.DestinationRoot, "config.yaml"))
	})

	t.Run("rename error after completed publication is truthful", func(t *testing.T) {
		input := validInput(t)
		plan, planErr := prepareInventory(input)
		if planErr != nil {
			t.Fatal(planErr)
		}
		sentinel := errors.New("rename response lost")
		fixture := linuxTestFixture{renameNoReplace: func(call linuxRenameCall) error {
			if call.destination != expectedDestinations[2] {
				return unix.Renameat2(call.oldDirFD, call.oldName, call.newDirFD, call.newName, call.flags)
			}
			if err := unix.Renameat2(call.oldDirFD, call.oldName, call.newDirFD, call.newName, call.flags); err != nil {
				return err
			}
			return sentinel
		}}
		result, err := runLinuxFixture(context.Background(), input, fixture)
		assertStopping(t, result, err, 2, true, sentinel)
		assertStatusRange(t, result, 0, 2, StatusCreated)
		assertInstalledPrefix(t, input.DestinationRoot, plan, 3)
		assertNoTemporaryFiles(t, input.DestinationRoot)
	})
}

func TestMaterializeCancellationAndDeadlineEvidence(t *testing.T) {
	t.Run("context wins simultaneous root custody failure", func(t *testing.T) {
		input := validInput(t)
		ctx, cancel := context.WithCancel(context.Background())
		detached := input.DestinationRoot + "-detached"
		fixture := linuxTestFixture{beforeRootVerify: func(index int) error {
			if index != 0 {
				return nil
			}
			if err := os.Rename(input.DestinationRoot, detached); err != nil {
				return err
			}
			if err := os.Mkdir(input.DestinationRoot, 0755); err != nil {
				return err
			}
			cancel()
			return nil
		}}
		result, err := runLinuxFixture(ctx, input, fixture)
		assertStopping(t, result, err, 0, false, context.Canceled)
		if entries, readErr := os.ReadDir(input.DestinationRoot); readErr != nil || len(entries) != 0 {
			t.Fatalf("replacement root received output: %v %v", entries, readErr)
		}
	})

	t.Run("expired on entry", func(t *testing.T) {
		input := validInput(t)
		plan, planErr := prepareInventory(input)
		if planErr != nil {
			t.Fatal(planErr)
		}
		ctx, cancel := context.WithDeadline(context.Background(), time.Unix(1, 0))
		defer cancel()
		result, err := Materialize(ctx, input)
		assertInventoryMatchesPlan(t, result, plan)
		assertStopping(t, result, err, 0, false, context.DeadlineExceeded)
		if _, statErr := os.Stat(input.DestinationRoot); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("expired call traversed destination: %v", statErr)
		}
	})

	tests := []struct {
		name      string
		phase     linuxPhase
		published bool
		deadline  bool
	}{
		{name: "cancel before publication", phase: phaseAfterSync},
		{name: "cancel after publication", phase: phaseAfterRename, published: true},
		{name: "deadline before publication", phase: phaseAfterSync, deadline: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := validInput(t)
			plan, planErr := prepareInventory(input)
			if planErr != nil {
				t.Fatal(planErr)
			}
			var ctx context.Context
			var stop func()
			if test.deadline {
				controlled := newControlledDeadline()
				ctx, stop = controlled, controlled.expire
			} else {
				cancelCtx, cancel := context.WithCancel(context.Background())
				ctx, stop = cancelCtx, cancel
			}
			fixture := linuxTestFixture{phase: func(phase linuxPhase, destination string, _ int) error {
				if phase == test.phase && destination == expectedDestinations[2] {
					stop()
				}
				return nil
			}}
			result, err := runLinuxFixture(ctx, input, fixture)
			assertInventoryMatchesPlan(t, result, plan)
			cause := context.Canceled
			if test.deadline {
				cause = context.DeadlineExceeded
			}
			assertStopping(t, result, err, 2, test.published, cause)
			assertStatusRange(t, result, 0, 2, StatusCreated)
			if _, statErr := os.Stat(filepath.Join(input.DestinationRoot, filepath.FromSlash(expectedDestinations[2]))); test.published && statErr != nil {
				t.Fatalf("published file missing: %v", statErr)
			} else if !test.published && !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("unpublished file present: %v", statErr)
			}
			assertNoTemporaryFiles(t, input.DestinationRoot)
		})
	}
}

func TestMaterializeInjectedFailuresCleanAndRetry(t *testing.T) {
	sentinel := errors.New("injected failure")
	tests := []struct {
		name     string
		fixture  func(string) linuxTestFixture
		expected error
	}{
		{name: "write", fixture: func(target string) linuxTestFixture {
			return linuxTestFixture{write: func(destination string, fd int, data []byte) (int, error) {
				if destination == target {
					return 0, sentinel
				}
				return unix.Write(fd, data)
			}}
		}, expected: sentinel},
		{name: "sync", fixture: func(target string) linuxTestFixture {
			return linuxTestFixture{sync: func(destination string, fd int) error {
				if destination == target {
					return sentinel
				}
				return unix.Fsync(fd)
			}}
		}, expected: sentinel},
		{name: "pre-publication", fixture: func(target string) linuxTestFixture {
			return linuxTestFixture{phase: func(phase linuxPhase, destination string, _ int) error {
				if phase == phaseAfterSync && destination == target {
					return sentinel
				}
				return nil
			}}
		}, expected: sentinel},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := validInput(t)
			plan, planErr := prepareInventory(input)
			if planErr != nil {
				t.Fatal(planErr)
			}
			fixture := test.fixture(expectedDestinations[2])
			result, err := runLinuxFixture(context.Background(), input, fixture)
			assertStopping(t, result, err, 2, false, test.expected)
			assertStatusRange(t, result, 0, 2, StatusCreated)
			assertInstalledPrefix(t, input.DestinationRoot, plan, 2)
			assertAbsent(t, filepath.Join(input.DestinationRoot, filepath.FromSlash(expectedDestinations[2])))
			assertNoTemporaryFiles(t, input.DestinationRoot)
			result, err = Materialize(context.Background(), input)
			if err != nil {
				t.Fatal(err)
			}
			assertEntry(t, result.Entries[0], StatusPreserved, false)
			assertEntry(t, result.Entries[1], StatusPreserved, false)
			assertStatuses(t, result, 2, StatusCreated, StatusCreated)
			assertInstalledBytes(t, input.DestinationRoot, plan)
		})
	}
}

func TestMaterializeRenameNoReplaceUnavailableHasNoFallback(t *testing.T) {
	for _, injected := range []error{unix.ENOSYS, unix.EOPNOTSUPP, unix.EINVAL} {
		t.Run(injected.Error(), func(t *testing.T) {
			input := validInput(t)
			fixture := linuxTestFixture{renameNoReplace: func(call linuxRenameCall) error {
				if call.destination == expectedDestinations[2] {
					return injected
				}
				return unix.Renameat2(call.oldDirFD, call.oldName, call.newDirFD, call.newName, call.flags)
			}}
			result, err := runLinuxFixture(context.Background(), input, fixture)
			assertStopping(t, result, err, 2, false, injected)
			assertStatusRange(t, result, 0, 2, StatusCreated)
			if _, statErr := os.Lstat(filepath.Join(input.DestinationRoot, filepath.FromSlash(expectedDestinations[2]))); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("fallback published failed destination: %v", statErr)
			}
			assertNoTemporaryFiles(t, input.DestinationRoot)
		})
	}
}

func TestMaterializeRootAndParentReplacementCustody(t *testing.T) {
	t.Run("root before publication", func(t *testing.T) {
		input := validInput(t)
		detached := input.DestinationRoot + "-detached"
		replaced := false
		fixture := linuxTestFixture{phase: func(phase linuxPhase, destination string, _ int) error {
			if phase == phaseAfterSync && destination == "config.yaml" && !replaced {
				replaced = true
				if err := os.Rename(input.DestinationRoot, detached); err != nil {
					return err
				}
				return os.Mkdir(input.DestinationRoot, 0755)
			}
			return nil
		}}
		result, err := runLinuxFixture(context.Background(), input, fixture)
		assertStopping(t, result, err, 0, false, nil)
		assertAbsent(t, filepath.Join(detached, "config.yaml"))
		assertAbsent(t, filepath.Join(input.DestinationRoot, "config.yaml"))
		if entries, readErr := os.ReadDir(input.DestinationRoot); readErr != nil || len(entries) != 0 {
			t.Fatalf("replacement root received output: %v %v", entries, readErr)
		}
		assertNoTemporaryFiles(t, detached)
	})

	t.Run("root after publication", func(t *testing.T) {
		input := validInput(t)
		plan, planErr := prepareInventory(input)
		if planErr != nil {
			t.Fatal(planErr)
		}
		detached := input.DestinationRoot + "-detached"
		replaced := false
		var rootBefore os.FileInfo
		var fileBefore regularFileSnapshot
		fixture := linuxTestFixture{phase: func(phase linuxPhase, destination string, _ int) error {
			if phase == phaseAfterRename && destination == "config.yaml" && !replaced {
				replaced = true
				rootBefore, _ = os.Stat(input.DestinationRoot)
				fileBefore = regularSnapshot(t, filepath.Join(input.DestinationRoot, "config.yaml"))
				if err := os.Rename(input.DestinationRoot, detached); err != nil {
					return err
				}
				return os.Mkdir(input.DestinationRoot, 0755)
			}
			return nil
		}}
		result, err := runLinuxFixture(context.Background(), input, fixture)
		assertStopping(t, result, err, 0, true, nil)
		detachedRoot, statErr := os.Stat(detached)
		if statErr != nil || rootBefore == nil || !os.SameFile(rootBefore, detachedRoot) {
			t.Fatalf("detached root identity changed: %v", statErr)
		}
		publishedPath := filepath.Join(detached, "config.yaml")
		if after := regularSnapshot(t, publishedPath); after != fileBefore {
			t.Fatalf("post-publication file identity changed: before=%#v after=%#v", fileBefore, after)
		}
		if data, readErr := os.ReadFile(publishedPath); readErr != nil || !bytes.Equal(data, plan.files[0].content) {
			t.Fatalf("post-publication bytes mismatch: %v", readErr)
		}
		assertAbsent(t, filepath.Join(input.DestinationRoot, "config.yaml"))
		if entries, readErr := os.ReadDir(input.DestinationRoot); readErr != nil || len(entries) != 0 {
			t.Fatalf("replacement root received output: %v %v", entries, readErr)
		}

		input.DestinationRoot = detached
		result, err = Materialize(context.Background(), input)
		if err != nil {
			t.Fatal(err)
		}
		assertEntry(t, result.Entries[0], StatusPreserved, false)
		assertStatuses(t, result, 1, StatusCreated, StatusCreated)
	})

	t.Run("parent before publication", func(t *testing.T) {
		input := validInput(t)
		detached := filepath.Join(input.DestinationRoot, "prompts-detached")
		replaced := false
		fixture := linuxTestFixture{phase: func(phase linuxPhase, destination string, _ int) error {
			if phase == phaseAfterSync && destination == expectedDestinations[4] && !replaced {
				replaced = true
				parent := filepath.Join(input.DestinationRoot, "prompts")
				if err := os.Rename(parent, detached); err != nil {
					return err
				}
				return os.Mkdir(parent, 0755)
			}
			return nil
		}}
		result, err := runLinuxFixture(context.Background(), input, fixture)
		assertStopping(t, result, err, 4, false, nil)
		assertStatusRange(t, result, 0, 4, StatusCreated)
		assertAbsent(t, filepath.Join(detached, filepath.Base(expectedDestinations[4])))
		assertAbsent(t, filepath.Join(input.DestinationRoot, filepath.FromSlash(expectedDestinations[4])))
		assertNoTemporaryFiles(t, detached)
	})

	t.Run("parent after publication", func(t *testing.T) {
		input := validInput(t)
		plan, planErr := prepareInventory(input)
		if planErr != nil {
			t.Fatal(planErr)
		}
		detached := filepath.Join(input.DestinationRoot, "prompts-detached")
		replaced := false
		var parentBefore os.FileInfo
		var fileBefore regularFileSnapshot
		fixture := linuxTestFixture{phase: func(phase linuxPhase, destination string, _ int) error {
			if phase == phaseAfterRename && destination == expectedDestinations[4] && !replaced {
				replaced = true
				parent := filepath.Join(input.DestinationRoot, "prompts")
				published := filepath.Join(input.DestinationRoot, filepath.FromSlash(destination))
				parentBefore, _ = os.Stat(parent)
				fileBefore = regularSnapshot(t, published)
				if err := os.Rename(parent, detached); err != nil {
					return err
				}
				return os.Mkdir(parent, 0755)
			}
			return nil
		}}
		result, err := runLinuxFixture(context.Background(), input, fixture)
		assertStopping(t, result, err, 4, true, nil)
		assertStatusRange(t, result, 0, 4, StatusCreated)
		detachedParent, statErr := os.Stat(detached)
		if statErr != nil || parentBefore == nil || !os.SameFile(parentBefore, detachedParent) {
			t.Fatalf("detached parent identity changed: %v", statErr)
		}
		published := filepath.Join(detached, filepath.Base(expectedDestinations[4]))
		if after := regularSnapshot(t, published); after != fileBefore {
			t.Fatalf("post-publication parent file identity changed: before=%#v after=%#v", fileBefore, after)
		}
		if data, readErr := os.ReadFile(published); readErr != nil || !bytes.Equal(data, plan.files[4].content) {
			t.Fatalf("post-publication parent bytes mismatch: %v", readErr)
		}
		if entries, readErr := os.ReadDir(filepath.Join(input.DestinationRoot, "prompts")); readErr != nil || len(entries) != 0 {
			t.Fatalf("replacement parent received output: %v %v", entries, readErr)
		}
		assertNoTemporaryFiles(t, detached)
	})
}

func TestMaterializePermissionFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("actual permission denial requires an unprivileged process")
	}
	input := validInput(t)
	if err := os.MkdirAll(input.DestinationRoot, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(input.DestinationRoot, 0700) })
	result, err := Materialize(context.Background(), input)
	assertStopping(t, result, err, 0, false, fs.ErrPermission)
	assertNoTemporaryFiles(t, input.DestinationRoot)
}

func runLinuxFixture(ctx context.Context, input Input, fixture linuxTestFixture) (Result, error) {
	plan, err := prepareInventory(input)
	if err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return operationFailure(plan.result, 0, false, err)
	}
	return publishHeld(ctx, input, plan, fixture)
}

func assertStatuses(t *testing.T, result Result, start int, first, rest Status) {
	t.Helper()
	assertInventoryShape(t, result)
	for index := start; index < len(result.Entries); index++ {
		want := rest
		if index == start {
			want = first
		}
		assertEntry(t, result.Entries[index], want, false)
	}
}

func assertStatusRange(t *testing.T, result Result, start, end int, status Status) {
	t.Helper()
	assertInventoryShape(t, result)
	for index := start; index < end; index++ {
		assertEntry(t, result.Entries[index], status, false)
	}
}

func assertEntry(t *testing.T, entry Entry, status Status, publication bool) {
	t.Helper()
	if entry.DestinationPath == "" || !strings.HasPrefix(entry.ContentRef.BlobRef, "sha256:") || len(entry.ContentRef.BlobRef) != len("sha256:")+64 || entry.ContentRef.ByteLength < 0 {
		t.Fatalf("entry identity evidence mismatch: %#v", entry)
	}
	if entry.Status != status {
		t.Fatalf("entry %s status=%s want=%s", entry.DestinationPath, entry.Status, status)
	}
	switch status {
	case StatusPreserved:
		if entry.ObservedType == nil || *entry.ObservedType != ObservedRegular || entry.PublicationCompleted != nil {
			t.Fatalf("preserved pointer evidence mismatch: %#v", entry)
		}
	case StatusConflict:
		if entry.ObservedType == nil || entry.PublicationCompleted != nil {
			t.Fatalf("conflict pointer evidence mismatch: %#v", entry)
		}
	case StatusFailed:
		if entry.ObservedType != nil || entry.PublicationCompleted == nil || *entry.PublicationCompleted != publication {
			t.Fatalf("failed pointer evidence mismatch: %#v", entry)
		}
	default:
		if entry.ObservedType != nil || entry.PublicationCompleted != nil {
			t.Fatalf("status pointer evidence mismatch: %#v", entry)
		}
	}
}

func assertStopping(t *testing.T, result Result, err error, failedIndex int, publication bool, cause error) {
	t.Helper()
	assertInventoryShape(t, result)
	var operationErr *OperationError
	if !errors.As(err, &operationErr) || len(result.Entries) != len(expectedDestinations) || operationErr.DestinationPath != result.Entries[failedIndex].DestinationPath {
		t.Fatalf("result=%#v err=%#v", result, err)
	}
	if cause != nil && !errors.Is(err, cause) {
		t.Fatalf("cause=%#v want %#v", operationErr.Cause, cause)
	}
	if cause == context.Canceled || cause == context.DeadlineExceeded {
		if operationErr.Cause != cause {
			t.Fatalf("context cause=%#v want exact %#v", operationErr.Cause, cause)
		}
	}
	assertEntry(t, result.Entries[failedIndex], StatusFailed, publication)
	for index := failedIndex + 1; index < len(result.Entries); index++ {
		assertEntry(t, result.Entries[index], StatusUnattempted, false)
	}
}

func assertInventoryShape(t *testing.T, result Result) {
	t.Helper()
	if len(result.Entries) != len(expectedDestinations) {
		t.Fatalf("result entries=%d want=%d", len(result.Entries), len(expectedDestinations))
	}
	for index, entry := range result.Entries {
		if entry.DestinationPath != expectedDestinations[index] {
			t.Fatalf("entry %d path=%q want=%q", index, entry.DestinationPath, expectedDestinations[index])
		}
	}
}

func assertInventoryMatchesPlan(t *testing.T, result Result, plan materializationPlan) {
	t.Helper()
	assertInventoryShape(t, result)
	if len(result.Entries) != len(plan.result.Entries) {
		t.Fatalf("result entries=%d plan entries=%d", len(result.Entries), len(plan.result.Entries))
	}
	for index, entry := range result.Entries {
		if entry.DestinationPath != plan.result.Entries[index].DestinationPath || entry.ContentRef != plan.result.Entries[index].ContentRef {
			t.Fatalf("entry %d identity=%#v want=%#v", index, entry, plan.result.Entries[index])
		}
	}
}

func assertInstalledBytes(t *testing.T, root string, plan materializationPlan) {
	t.Helper()
	assertInstalledPrefix(t, root, plan, len(plan.files))
}

func assertExactInstalledAndResult(t *testing.T, input Input, result Result) {
	t.Helper()
	expected := make(map[string][]byte, len(input.SeedBinding.Members))
	for _, member := range input.SeedBinding.Members {
		data, err := input.Session.ReadMember(member.Path)
		if err != nil {
			t.Fatal(err)
		}
		var destination string
		switch {
		case strings.HasPrefix(member.Path, "share/chorus-review/prompts/user-config-seed/"):
			destination = path.Join("prompts", path.Base(member.Path))
		case member.Path == "share/chorus-review/config/user-config-seed/config-template.yaml":
			destination = "config.yaml"
			data = []byte("configuration_version: 1\nprofiles_catalog: profiles.yaml\nfocuses_catalog: focuses.yaml\nprompts_catalog: prompts.yaml\ntarget_catalog: target-catalog.yaml\nstorage_root: " + input.StorageRoot + "\n")
		case strings.HasPrefix(member.Path, "share/chorus-review/config/user-config-seed/"):
			destination = path.Base(member.Path)
		default:
			t.Fatalf("unexpected seed source %q", member.Path)
		}
		expected[destination] = data
	}
	if len(expected) != len(expectedDestinations) {
		t.Fatalf("independent expected inventory=%d", len(expected))
	}
	for index, destination := range expectedDestinations {
		data, ok := expected[destination]
		if !ok {
			t.Fatalf("missing independent destination %q", destination)
		}
		sum := sha256.Sum256(data)
		wantRef := "sha256:" + fmt.Sprintf("%x", sum)
		entry := result.Entries[index]
		if entry.DestinationPath != destination || entry.ContentRef.BlobRef != wantRef || entry.ContentRef.ByteLength != int64(len(data)) {
			t.Fatalf("independent result entry %d mismatch: %#v", index, entry)
		}
		installed, err := os.ReadFile(filepath.Join(input.DestinationRoot, filepath.FromSlash(destination)))
		if err != nil || !bytes.Equal(installed, data) {
			t.Fatalf("independent installed bytes %s mismatch: %v", destination, err)
		}
	}
}

func assertInstalledPrefix(t *testing.T, root string, plan materializationPlan, count int) {
	t.Helper()
	for _, file := range plan.files[:count] {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file.destinationPath)))
		if err != nil || !bytes.Equal(got, file.content) {
			t.Fatalf("installed %s mismatch: %v", file.destinationPath, err)
		}
	}
}

func assertNoTemporaryFiles(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasPrefix(entry.Name(), temporaryPrefix) {
			t.Errorf("temporary file leaked: %s", name)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("scan temporary files: %v", err)
	}
}

func assertDirectoryModes(t *testing.T, root string) {
	t.Helper()
	for _, name := range []string{root, filepath.Join(root, "prompts")} {
		assertDirectoryMode(t, name)
	}
}

func assertDirectoryMode(t *testing.T, name string) {
	t.Helper()
	info, err := os.Stat(name)
	if err != nil || !info.IsDir() || info.Mode().Perm()&^0755 != 0 {
		t.Fatalf("directory %s mode=%v err=%v", name, info, err)
	}
}

type regularFileSnapshot struct {
	device uint64
	inode  uint64
	nlink  uint64
	mode   fs.FileMode
	size   int64
}

func regularSnapshot(t *testing.T, name string) regularFileSnapshot {
	t.Helper()
	info, err := os.Stat(name)
	if err != nil {
		t.Fatal(err)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatal("native stat unavailable")
	}
	return regularFileSnapshot{device: uint64(stat.Dev), inode: stat.Ino, nlink: uint64(stat.Nlink), mode: info.Mode(), size: info.Size()}
}

func assertAbsent(t *testing.T, name string) {
	t.Helper()
	if _, err := os.Lstat(name); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("path %s unexpectedly exists: %v", name, err)
	}
}

type renameBarrier struct {
	mu      sync.Mutex
	parties int
	gates   map[string]*renameGate
}

type renameGate struct {
	arrived int
	release chan struct{}
}

func newRenameBarrier(parties int) *renameBarrier {
	return &renameBarrier{parties: parties, gates: map[string]*renameGate{}}
}

func (b *renameBarrier) wait(destination string) {
	b.mu.Lock()
	gate := b.gates[destination]
	if gate == nil {
		gate = &renameGate{release: make(chan struct{})}
		b.gates[destination] = gate
	}
	gate.arrived++
	if gate.arrived == b.parties {
		close(gate.release)
	}
	release := gate.release
	b.mu.Unlock()
	<-release
}

type controlledDeadline struct {
	done chan struct{}
	once sync.Once
}

func newControlledDeadline() *controlledDeadline {
	return &controlledDeadline{done: make(chan struct{})}
}

func (c *controlledDeadline) Deadline() (time.Time, bool) { return time.Time{}, false }
func (c *controlledDeadline) Done() <-chan struct{}       { return c.done }
func (c *controlledDeadline) Value(any) any               { return nil }
func (c *controlledDeadline) Err() error {
	select {
	case <-c.done:
		return context.DeadlineExceeded
	default:
		return nil
	}
}
func (c *controlledDeadline) expire() { c.once.Do(func() { close(c.done) }) }
