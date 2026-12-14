//go:build darwin || linux

package inference

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

const (
	nativeRuntimeMaxEntries = 20000
	nativeRuntimeMaxBytes   = 1 << 30
	nativeRuntimeMaxFile    = 384 << 20
	nativeRuntimeMaxDepth   = 32
)

type nativeRuntimeItem struct {
	path, attr string
	kind       byte
	info       fs.FileInfo
}

// The runtime root is one explicitly selected installation directory. Open
// only names that the independent shape digest admits. Capture neither the
// name of an unexpected file nor any digest derived from its contents.
func observeNativeRuntimeTree(ctx context.Context, path string, expected NativeRuntimeTree) NativeRuntimeTree {
	var unknown NativeRuntimeTree
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" || path != expected.Root || !validNativeRecipeFile(nativeRecipeFile{path, expected.ShapeSHA256}) || !validNativeRecipeFile(nativeRecipeFile{path, expected.ContentsSHA256}) {
		return unknown
	}
	fi, err := os.Lstat(path)
	if err != nil || !fi.IsDir() {
		return unknown
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return unknown
	}
	defer root.Close()
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(fi, opened) {
		return unknown
	}
	var items []nativeRuntimeItem
	var total int64
	var collect func(string, int) bool
	collect = func(parent string, depth int) bool {
		if depth > nativeRuntimeMaxDepth || ctx.Err() != nil {
			return false
		}
		f, err := root.OpenFile(parent, os.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
		if err != nil {
			return false
		}
		defer f.Close()
		for {
			entries, end := f.ReadDir(128)
			if end != nil && end != io.EOF {
				return false
			}
			for _, entry := range entries {
				name := filepath.Join(parent, entry.Name())
				if len(items) >= nativeRuntimeMaxEntries || ctx.Err() != nil || !validNativeRuntimeName(name) {
					return false
				}
				info, err := root.Lstat(name)
				if err != nil {
					return false
				}
				item := nativeRuntimeItem{path: name, info: info}
				switch {
				case info.IsDir():
					item.kind = 'd'
				case info.Mode().IsRegular():
					if info.Size() < 0 || info.Size() > nativeRuntimeMaxFile || total+info.Size() > nativeRuntimeMaxBytes {
						return false
					}
					total += info.Size()
					item.kind = 'f'
					if info.Mode().Perm()&0111 != 0 {
						item.attr = "x"
					}
				case info.Mode()&os.ModeSymlink != 0:
					link, err := root.Readlink(name)
					if err != nil || filepath.IsAbs(link) || len(link) > 1024 || !utf8.ValidString(link) || strings.ContainsAny(link, "\x00\t\r\n\\") {
						return false
					}
					item.kind, item.attr = 'l', link
				default:
					return false
				}
				items = append(items, item)
				if item.kind == 'd' && !collect(name, depth+1) {
					return false
				}
			}
			if end == io.EOF {
				return true
			}
		}
	}
	if !collect(".", 0) || len(items) == 0 {
		return unknown
	}
	slices.SortFunc(items, func(a, b nativeRuntimeItem) int { return strings.Compare(a.path, b.path) })
	shape := sha256.New()
	for _, item := range items {
		fmt.Fprintf(shape, "%c\t%s\t%s\n", item.kind, item.path, item.attr)
		if item.kind == 'l' {
			literal := filepath.Clean(filepath.Join(filepath.Dir(item.path), item.attr))
			at, ok := slices.BinarySearchFunc(items, literal, func(item nativeRuntimeItem, name string) int { return strings.Compare(item.path, name) })
			if !ok || items[at].kind != 'f' {
				return unknown
			}
		}
	}
	observed := NativeRuntimeTree{Root: path, ShapeSHA256: fmt.Sprintf("sha256:%x", shape.Sum(nil))}
	if observed.ShapeSHA256 != expected.ShapeSHA256 {
		return observed
	}
	content := sha256.New()
	for _, item := range items {
		if item.kind != 'f' {
			continue
		}
		digest := nativeRuntimeFileDigest(ctx, root, item)
		if digest == "" {
			return unknown
		}
		fmt.Fprintf(content, "%s\t%s\n", item.path, digest)
	}
	observed.ContentsSHA256 = fmt.Sprintf("sha256:%x", content.Sum(nil))
	return observed
}

func validNativeRuntimeName(name string) bool {
	return name != "." && len(name) <= 1024 && fs.ValidPath(name) && !strings.ContainsAny(name, "\x00\t\r\n\\")
}

func nativeRuntimeFileDigest(ctx context.Context, root *os.Root, item nativeRuntimeItem) string {
	if ctx.Err() != nil {
		return ""
	}
	f, err := root.OpenFile(item.path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return ""
	}
	defer f.Close()
	check := func() bool {
		info, err := f.Stat()
		return err == nil && info.Mode().IsRegular() && os.SameFile(info, item.info) && info.Mode() == item.info.Mode() && info.Size() == item.info.Size() && info.ModTime() == item.info.ModTime()
	}
	if !check() {
		return ""
	}
	got := sha256.New()
	n, err := io.Copy(got, io.LimitReader(f, item.info.Size()+1))
	if err != nil || n != item.info.Size() || !check() || ctx.Err() != nil {
		return ""
	}
	return fmt.Sprintf("%x", got.Sum(nil))
}
