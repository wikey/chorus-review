//go:build linux || darwin

package installconfig

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"golang.org/x/sys/unix"
)

const (
	temporaryOpenFlags = unix.O_WRONLY | unix.O_CREAT | unix.O_EXCL | unix.O_NOFOLLOW | unix.O_CLOEXEC
	temporaryPrefix    = ".chorus-review-install-"
)

type linuxPhase string

const (
	phaseAfterTempOpen linuxPhase = "after_temp_open"
	phaseAfterWrite    linuxPhase = "after_write"
	phaseAfterSync     linuxPhase = "after_sync"
	phaseBeforeRename  linuxPhase = "before_rename"
	phaseAfterRename   linuxPhase = "after_rename"
	phaseAfterEEXIST   linuxPhase = "after_eexist"
)

type linuxOpenCall struct {
	dirfd int
	name  string
	flags int
	mode  uint32
}

type linuxRenameCall struct {
	destination        string
	oldDirFD, newDirFD int
	oldName, newName   string
	flags              uint
}

type linuxTestFixture struct {
	phase            func(linuxPhase, string, int) error
	beforeRootVerify func(int) error
	openat           func(linuxOpenCall) (int, error)
	write            func(string, int, []byte) (int, error)
	sync             func(string, int) error
	dirSync          func(string, int) error
	renameNoReplace  func(linuxRenameCall) error
	temporaryName    func() (string, error)
}

type directoryIdentity struct {
	device uint64
	inode  uint64
}

type heldDirectoryChain struct {
	fds      []int
	names    []string
	identity []directoryIdentity
	borrowed int
}

func platformSupported() bool { return true }

func publishPlatform(ctx context.Context, input Input, plan materializationPlan) (Result, error) {
	return publishHeld(ctx, input, plan, linuxTestFixture{})
}

func publishHeld(ctx context.Context, input Input, plan materializationPlan, fixture linuxTestFixture) (Result, error) {
	root, err := openAbsoluteDirectory(ctx, input.DestinationRoot, fixture)
	if err != nil {
		return operationFailure(plan.result, 0, false, contextCause(ctx, err))
	}
	defer root.close()

	for index := range plan.files {
		if err := ctx.Err(); err != nil {
			return operationFailure(plan.result, index, false, err)
		}
		if fixture.beforeRootVerify != nil {
			if err := fixture.beforeRootVerify(index); err != nil {
				return operationFailure(plan.result, index, false, contextCause(ctx, err))
			}
		}
		if err := root.verify(); err != nil {
			return operationFailure(plan.result, index, false, contextCause(ctx, err))
		}
		published, err := publishOne(ctx, root, plan.files[index], &plan.result.Entries[index], fixture)
		if err != nil {
			return operationFailure(plan.result, index, published, contextCause(ctx, err))
		}
	}
	return plan.result, nil
}

func publishOne(ctx context.Context, root *heldDirectoryChain, file plannedFile, entry *Entry, fixture linuxTestFixture) (bool, error) {
	parentParts := relativeComponents(path.Dir(file.destinationPath))
	parent, err := openRelativeDirectory(ctx, root.finalFD(), parentParts, fixture)
	if err != nil {
		return false, err
	}
	defer parent.close()
	if err := verifyCustody(root, parent); err != nil {
		return false, err
	}

	finalName := path.Base(file.destinationPath)
	observed, exists, err := observeFinal(parent.finalFD(), finalName)
	if err != nil {
		return false, err
	}
	if exists {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		if err := verifyCustody(root, parent); err != nil {
			return false, err
		}
		markExisting(entry, observed)
		return false, nil
	}

	temporaryName, temporaryFD, err := createTemporary(parent.finalFD(), fixture)
	if err != nil {
		return false, err
	}
	open := true
	owned := true
	cleanup := func(cause error) error {
		if owned && open {
			if unlinkErr := unlinkOwnedTemporary(parent.finalFD(), temporaryName, temporaryFD); unlinkErr != nil {
				cause = errors.Join(cause, unlinkErr)
			}
		}
		if open {
			_ = unix.Close(temporaryFD)
			open = false
		}
		return cause
	}

	if err := runLinuxPhase(ctx, fixture, phaseAfterTempOpen, file.destinationPath, temporaryFD); err != nil {
		return false, cleanup(err)
	}
	if _, err := verifyTemporary(parent.finalFD(), temporaryName, temporaryFD, 0); err != nil {
		return false, cleanup(err)
	}
	if err := writeAll(temporaryFD, file.content, file.destinationPath, fixture); err != nil {
		return false, cleanup(err)
	}
	if err := runLinuxPhase(ctx, fixture, phaseAfterWrite, file.destinationPath, temporaryFD); err != nil {
		return false, cleanup(err)
	}
	if _, err := verifyTemporary(parent.finalFD(), temporaryName, temporaryFD, int64(len(file.content))); err != nil {
		return false, cleanup(err)
	}
	if err := callSync(fixture, file.destinationPath, temporaryFD); err != nil {
		return false, cleanup(err)
	}
	if err := runLinuxPhase(ctx, fixture, phaseAfterSync, file.destinationPath, temporaryFD); err != nil {
		return false, cleanup(err)
	}
	if err := runLinuxPhase(ctx, fixture, phaseBeforeRename, file.destinationPath, temporaryFD); err != nil {
		return false, cleanup(err)
	}
	if err := verifyCustody(root, parent); err != nil {
		return false, cleanup(err)
	}
	if err := syncConfigAncestors(root, parent); err != nil {
		return false, cleanup(err)
	}
	if err := verifyCustody(root, parent); err != nil {
		return false, cleanup(err)
	}
	if named, err := verifyTemporary(parent.finalFD(), temporaryName, temporaryFD, int64(len(file.content))); err != nil {
		owned = named
		return false, cleanup(err)
	}

	rename := linuxRenameCall{destination: file.destinationPath, oldDirFD: parent.finalFD(), oldName: temporaryName, newDirFD: parent.finalFD(), newName: finalName, flags: renameNoReplaceFlag}
	err = callRenameNoReplace(fixture, rename)
	if err == nil {
		owned = false
		if err := runLinuxPhase(ctx, fixture, phaseAfterRename, file.destinationPath, -1); err != nil {
			return true, cleanup(err)
		}
		if err := verifyCustody(root, parent); err != nil {
			return true, cleanup(err)
		}
		if err := syncFinalDirectory(fixture, file.destinationPath, parent.finalFD()); err != nil {
			return true, cleanup(err)
		}
		if err := verifyCustody(root, parent); err != nil {
			return true, cleanup(err)
		}
		if _, err := verifyTemporary(parent.finalFD(), finalName, temporaryFD, int64(len(file.content))); err != nil {
			return true, cleanup(fmt.Errorf("published file custody: %w", err))
		}
		closeErr := unix.Close(temporaryFD)
		open = false
		if closeErr != nil {
			return true, closeErr
		}
		markCreated(entry)
		return true, nil
	}
	temporaryNamed, finalNamed, locationErr := locateTemporary(parent.finalFD(), temporaryName, finalName, temporaryFD)
	if finalNamed && !temporaryNamed {
		owned = false
		if closeErr := unix.Close(temporaryFD); closeErr != nil {
			open = false
			return true, errors.Join(err, closeErr)
		}
		open = false
		return true, errors.Join(err, verifyCustody(root, parent), locationErr)
	}
	if !temporaryNamed {
		owned = false
		return false, cleanup(errors.Join(err, locationErr, errors.New("private temporary file location is unknown")))
	}
	if !errors.Is(err, unix.EEXIST) {
		return false, cleanup(err)
	}
	if err := cleanup(nil); err != nil {
		return false, err
	}
	owned = false
	if err := runLinuxPhase(ctx, fixture, phaseAfterEEXIST, file.destinationPath, -1); err != nil {
		return false, err
	}
	observed, exists, err = observeFinal(parent.finalFD(), finalName)
	if err != nil {
		return false, err
	}
	if !exists {
		return false, errors.New("no-replace winner disappeared before observation")
	}
	if err := verifyCustody(root, parent); err != nil {
		return false, err
	}
	markExisting(entry, observed)
	return false, nil
}

func openAbsoluteDirectory(ctx context.Context, root string, fixture linuxTestFixture) (*heldDirectoryChain, error) {
	anchor, err := callOpenat(fixture, linuxOpenCall{dirfd: unix.AT_FDCWD, name: "/", flags: directoryOpenFlags})
	if err != nil {
		return nil, err
	}
	identity, err := identifyDirectory(anchor)
	if err != nil {
		_ = unix.Close(anchor)
		return nil, err
	}
	chain := &heldDirectoryChain{fds: []int{anchor}, identity: []directoryIdentity{identity}}
	for _, component := range absoluteComponents(root) {
		if err := ctx.Err(); err != nil {
			chain.close()
			return nil, err
		}
		fd, id, err := descendDirectory(chain.finalFD(), component, fixture)
		if err != nil {
			chain.close()
			return nil, err
		}
		chain.names = append(chain.names, component)
		chain.fds = append(chain.fds, fd)
		chain.identity = append(chain.identity, id)
	}
	return chain, nil
}

func openRelativeDirectory(ctx context.Context, rootFD int, components []string, fixture linuxTestFixture) (*heldDirectoryChain, error) {
	identity, err := identifyDirectory(rootFD)
	if err != nil {
		return nil, err
	}
	chain := &heldDirectoryChain{fds: []int{rootFD}, identity: []directoryIdentity{identity}, borrowed: 1}
	for _, component := range components {
		if err := ctx.Err(); err != nil {
			chain.close()
			return nil, err
		}
		fd, id, err := descendDirectory(chain.finalFD(), component, fixture)
		if err != nil {
			chain.close()
			return nil, err
		}
		chain.names = append(chain.names, component)
		chain.fds = append(chain.fds, fd)
		chain.identity = append(chain.identity, id)
	}
	return chain, nil
}

func descendDirectory(parentFD int, name string, fixture linuxTestFixture) (int, directoryIdentity, error) {
	fd, err := callOpenat(fixture, linuxOpenCall{dirfd: parentFD, name: name, flags: directoryOpenFlags})
	if errors.Is(err, unix.ENOENT) {
		if mkdirErr := unix.Mkdirat(parentFD, name, 0755); mkdirErr != nil && !errors.Is(mkdirErr, unix.EEXIST) {
			return -1, directoryIdentity{}, mkdirErr
		}
		fd, err = callOpenat(fixture, linuxOpenCall{dirfd: parentFD, name: name, flags: directoryOpenFlags})
	}
	if err != nil {
		return -1, directoryIdentity{}, err
	}
	identity, err := identifyDirectory(fd)
	if err != nil {
		_ = unix.Close(fd)
		return -1, directoryIdentity{}, err
	}
	return fd, identity, nil
}

func identifyDirectory(fd int) (directoryIdentity, error) {
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return directoryIdentity{}, err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR {
		return directoryIdentity{}, errors.New("held path is not a directory")
	}
	return directoryIdentity{device: uint64(stat.Dev), inode: stat.Ino}, nil
}

func (chain *heldDirectoryChain) verify() error {
	for index, name := range chain.names {
		var stat unix.Stat_t
		if err := unix.Fstatat(chain.fds[index], name, &stat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			return fmt.Errorf("directory custody mismatch at %q: %w", name, err)
		}
		observed := directoryIdentity{device: uint64(stat.Dev), inode: stat.Ino}
		if stat.Mode&unix.S_IFMT != unix.S_IFDIR || observed != chain.identity[index+1] {
			return fmt.Errorf("directory custody mismatch at %q", name)
		}
	}
	return nil
}

func (chain *heldDirectoryChain) finalFD() int { return chain.fds[len(chain.fds)-1] }

func (chain *heldDirectoryChain) close() {
	for index := len(chain.fds) - 1; index >= chain.borrowed; index-- {
		_ = unix.Close(chain.fds[index])
	}
}

func verifyCustody(root, parent *heldDirectoryChain) error {
	if err := root.verify(); err != nil {
		return err
	}
	return parent.verify()
}

func observeFinal(parentFD int, name string) (ObservedType, bool, error) {
	var stat unix.Stat_t
	if err := unix.Fstatat(parentFD, name, &stat, unix.AT_SYMLINK_NOFOLLOW); errors.Is(err, unix.ENOENT) {
		return "", false, nil
	} else if err != nil {
		return "", false, err
	}
	switch stat.Mode & unix.S_IFMT {
	case unix.S_IFREG:
		return ObservedRegular, true, nil
	case unix.S_IFLNK:
		return ObservedSymlink, true, nil
	case unix.S_IFDIR:
		return ObservedDirectory, true, nil
	default:
		return ObservedSpecial, true, nil
	}
}

func markExisting(entry *Entry, observed ObservedType) {
	if observed == ObservedRegular {
		markObserved(entry, StatusPreserved, observed)
		return
	}
	markObserved(entry, StatusConflict, observed)
}

func createTemporary(parentFD int, fixture linuxTestFixture) (string, int, error) {
	for attempt := 0; attempt < 128; attempt++ {
		name, err := nextTemporaryName(fixture)
		if err != nil {
			return "", -1, err
		}
		fd, err := callOpenat(fixture, linuxOpenCall{dirfd: parentFD, name: name, flags: temporaryOpenFlags, mode: 0600})
		if errors.Is(err, unix.EEXIST) {
			continue
		}
		if err != nil {
			return "", -1, err
		}
		var stat unix.Stat_t
		if err := unix.Fstat(fd, &stat); err != nil || stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Nlink != 1 {
			_ = unlinkOwnedTemporary(parentFD, name, fd)
			_ = unix.Close(fd)
			if err != nil {
				return "", -1, err
			}
			return "", -1, errors.New("private temporary file identity mismatch")
		}
		return name, fd, nil
	}
	return "", -1, errors.New("private temporary name attempts exhausted")
}

func verifyTemporary(parentFD int, name string, fd int, byteLength int64) (bool, error) {
	var held, named unix.Stat_t
	if err := unix.Fstat(fd, &held); err != nil {
		return false, err
	}
	if err := unix.Fstatat(parentFD, name, &named, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return false, err
	}
	same := uint64(held.Dev) == uint64(named.Dev) && held.Ino == named.Ino
	if !same {
		return false, errors.New("private temporary file custody mismatch")
	}
	if held.Mode&unix.S_IFMT != unix.S_IFREG || named.Mode&unix.S_IFMT != unix.S_IFREG || held.Nlink != 1 || named.Nlink != 1 || held.Size != byteLength || named.Size != byteLength {
		return true, errors.New("private temporary file custody mismatch")
	}
	return true, nil
}

func locateTemporary(parentFD int, temporaryName, finalName string, fd int) (temporaryNamed, finalNamed bool, err error) {
	var held unix.Stat_t
	if err := unix.Fstat(fd, &held); err != nil {
		return false, false, err
	}
	temporaryNamed, temporaryErr := nameMatchesHeld(parentFD, temporaryName, held)
	finalNamed, finalErr := nameMatchesHeld(parentFD, finalName, held)
	return temporaryNamed, finalNamed, errors.Join(temporaryErr, finalErr)
}

func unlinkOwnedTemporary(parentFD int, name string, fd int) error {
	var held unix.Stat_t
	if err := unix.Fstat(fd, &held); err != nil {
		return fmt.Errorf("identify private temporary file before removal: %w", err)
	}
	temporaryNamed, err := nameMatchesHeld(parentFD, name, held)
	if err != nil {
		return fmt.Errorf("verify private temporary file before removal: %w", err)
	}
	if !temporaryNamed {
		return errors.New("private temporary file name no longer identifies this attempt")
	}
	if err := unix.Unlinkat(parentFD, name, 0); err != nil {
		return fmt.Errorf("remove private temporary file: %w", err)
	}
	return nil
}

func nameMatchesHeld(parentFD int, name string, held unix.Stat_t) (bool, error) {
	var named unix.Stat_t
	if err := unix.Fstatat(parentFD, name, &named, unix.AT_SYMLINK_NOFOLLOW); errors.Is(err, unix.ENOENT) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return uint64(held.Dev) == uint64(named.Dev) && held.Ino == named.Ino, nil
}

func nextTemporaryName(fixture linuxTestFixture) (string, error) {
	if fixture.temporaryName != nil {
		return fixture.temporaryName()
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	return temporaryPrefix + hex.EncodeToString(random[:]), nil
}

func writeAll(fd int, data []byte, destination string, fixture linuxTestFixture) error {
	for len(data) != 0 {
		written, err := callWrite(fixture, destination, fd, data)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return err
		}
		if written == 0 {
			return io.ErrShortWrite
		}
		data = data[written:]
	}
	return nil
}

func callWrite(fixture linuxTestFixture, destination string, fd int, data []byte) (int, error) {
	if fixture.write != nil {
		return fixture.write(destination, fd, data)
	}
	return unix.Write(fd, data)
}

func callSync(fixture linuxTestFixture, destination string, fd int) error {
	if fixture.sync != nil {
		return fixture.sync(destination, fd)
	}
	return unix.Fsync(fd)
}

// Sync names before publishing a file beneath them. A previous attempt may
// have created a directory even if it did not get as far as the rename.
func syncConfigAncestors(root, parent *heldDirectoryChain) error {
	for _, fd := range root.fds[:len(root.fds)-1] {
		// Non-writable system ancestors cannot contain a name created by this
		// unprivileged writer. Writable ancestors can, including on retry.
		err := unix.Faccessat(fd, ".", unix.W_OK, 0)
		if errors.Is(err, unix.EACCES) || errors.Is(err, unix.EPERM) || errors.Is(err, unix.EROFS) {
			continue
		}
		if err != nil {
			return err
		}
		if err := syncDirectoryFD(fd); err != nil {
			return err
		}
	}
	for _, fd := range parent.fds[:len(parent.fds)-1] {
		if err := syncDirectoryFD(fd); err != nil {
			return err
		}
	}
	return nil
}

func syncFinalDirectory(fixture linuxTestFixture, destination string, fd int) error {
	if fixture.dirSync != nil {
		return fixture.dirSync(destination, fd)
	}
	return syncDirectoryFD(fd)
}

func runLinuxPhase(ctx context.Context, fixture linuxTestFixture, phase linuxPhase, destination string, temporaryFD int) error {
	var err error
	if fixture.phase != nil {
		err = fixture.phase(phase, destination, temporaryFD)
	}
	if contextErr := ctx.Err(); contextErr != nil {
		return contextErr
	}
	return err
}

func callOpenat(fixture linuxTestFixture, call linuxOpenCall) (int, error) {
	if fixture.openat != nil {
		return fixture.openat(call)
	}
	return unix.Openat(call.dirfd, call.name, call.flags, call.mode)
}

func callRenameNoReplace(fixture linuxTestFixture, call linuxRenameCall) error {
	if fixture.renameNoReplace != nil {
		return fixture.renameNoReplace(call)
	}
	return renameAtNoReplace(call)
}

func absoluteComponents(root string) []string {
	if root == "/" {
		return nil
	}
	return strings.Split(strings.TrimPrefix(root, "/"), "/")
}

func relativeComponents(parent string) []string {
	if parent == "." {
		return nil
	}
	return strings.Split(parent, "/")
}

func contextCause(ctx context.Context, fallback error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return fallback
}
