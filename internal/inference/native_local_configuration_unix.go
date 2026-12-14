//go:build darwin || linux

package inference

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// Only declared configuration inputs are inspected. In particular managed
// policy presence is a refusal, never permission to read the policy contents.
func observeNativeLocalConfiguration(config NativeLocalConfiguration) LaunchSupport {
	for _, path := range config.PrivateDirectories {
		if !validNativeLocalPath(path) {
			return LaunchSupportUnobserved
		}
		physical, err := filepath.EvalSymlinks(path)
		if err != nil {
			return LaunchSupportUnobserved
		}
		if path != physical {
			return LaunchSupportUnassessed
		}
		info, err := os.Lstat(path)
		if err != nil {
			return LaunchSupportUnobserved
		}
		owner, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			return LaunchSupportUnobserved
		}
		if !info.IsDir() || info.Mode().Perm() != 0700 || int(owner.Uid) != os.Geteuid() {
			return LaunchSupportUnassessed
		}
	}
	for _, path := range config.AbsentFiles {
		if support := observeNativeAbsence(path); support != LaunchSupportScoped {
			return support
		}
	}
	for _, path := range config.EmptyPiStateFiles {
		name := filepath.Base(path)
		if !slices.Contains(config.PrivateDirectories, filepath.Dir(path)) || (name != "auth.json" && name != "models-store.json") {
			return LaunchSupportUnobserved
		}
		if support := observeNativeEmptyPiState(path); support != LaunchSupportScoped {
			return support
		}
	}
	if name := config.PiSubscriptionFile; name != "" {
		if filepath.Base(name) != "auth.json" || !slices.Contains(config.PrivateDirectories, filepath.Dir(name)) || !validNativeLocalPath(name) {
			return LaunchSupportUnobserved
		}
		if support := observeNativePiSubscription(name); support != LaunchSupportScoped {
			return support
		}
	}
	if config.UnmanagedClaude {
		account, err := user.Current()
		if err != nil || account.Username == "" || account.Username == "." || account.Username == ".." || strings.ContainsAny(account.Username, "/\\\x00\r\n\t") {
			return LaunchSupportUnobserved
		}
		for _, path := range []string{
			"/Library/Application Support/ClaudeCode/managed-settings.json",
			"/Library/Application Support/ClaudeCode/managed-settings.d",
			"/Library/Application Support/ClaudeCode/managed-mcp.json",
			"/Library/Managed Preferences/com.anthropic.claudecode.plist",
			filepath.Join("/Library/Managed Preferences", account.Username, "com.anthropic.claudecode.plist"),
		} {
			if support := observeNativeAbsence(path); support != LaunchSupportScoped {
				return support
			}
		}
	}
	return LaunchSupportScoped
}

// Pi's file backend can create two-byte state placeholders in key-only mode.
// This narrowly checks the isolated slot, not a user or provider auth store.
func observeNativeEmptyPiState(path string) LaunchSupport {
	if !validNativeLocalPath(path) {
		return LaunchSupportUnobserved
	}
	expected, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return LaunchSupportScoped
	}
	if err != nil {
		return LaunchSupportUnobserved
	}
	valid := func(info os.FileInfo) bool {
		stat, ok := info.Sys().(*syscall.Stat_t)
		return ok && info.Mode().IsRegular() && info.Mode().Perm() == 0600 && info.Size() == 2 && stat.Nlink == 1 && int(stat.Uid) == os.Geteuid()
	}
	if !valid(expected) {
		return LaunchSupportUnassessed
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return LaunchSupportUnobserved
	}
	defer f.Close()
	matches := func() bool {
		info, err := f.Stat()
		return err == nil && valid(info) && os.SameFile(info, expected) && info.ModTime() == expected.ModTime()
	}
	if !matches() {
		return LaunchSupportUnobserved
	}
	var body [2]byte
	if _, err := io.ReadFull(f, body[:]); err != nil || !matches() {
		return LaunchSupportUnobserved
	}
	if string(body[:]) != "{}" {
		return LaunchSupportUnassessed
	}
	return LaunchSupportScoped
}

// Pi's API-key records can invoke shell commands. Accept only the known
// built-in subscription record in the named private state slot. Pi owns
// login, refresh, and validity. This check never records a value or digest.
func observeNativePiSubscription(path string) LaunchSupport {
	const maxBytes = 64 << 10
	valid := func(info os.FileInfo) bool {
		stat, ok := info.Sys().(*syscall.Stat_t)
		return ok && info.Mode().IsRegular() && info.Mode().Perm() == 0600 && info.Size() > 0 && info.Size() <= maxBytes && stat.Nlink == 1 && int(stat.Uid) == os.Geteuid()
	}
	expected, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return LaunchSupportUnassessed
	}
	if err != nil {
		return LaunchSupportUnobserved
	}
	if !valid(expected) {
		return LaunchSupportUnassessed
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return LaunchSupportUnobserved
	}
	defer f.Close()
	matches := func(info os.FileInfo, err error) bool {
		return err == nil && valid(info) && os.SameFile(info, expected) && info.Size() == expected.Size() && info.ModTime() == expected.ModTime()
	}
	if !matches(f.Stat()) {
		return LaunchSupportUnobserved
	}
	body, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || int64(len(body)) != expected.Size() || !matches(f.Stat()) || !matches(os.Lstat(path)) {
		return LaunchSupportUnobserved
	}
	if !validNativePiSubscription(body) {
		return LaunchSupportUnassessed
	}
	return LaunchSupportScoped
}

func validNativePiSubscription(body []byte) bool {
	var providers map[string]json.RawMessage
	if json.Unmarshal(body, &providers) != nil || len(providers) != 1 {
		return false
	}
	var record map[string]json.RawMessage
	if json.Unmarshal(providers["openai-codex"], &record) != nil || len(record) != 5 || string(record["type"]) != `"oauth"` {
		return false
	}
	var expires int64
	if json.Unmarshal(record["expires"], &expires) != nil || expires <= 0 {
		return false
	}
	for _, field := range []string{"access", "refresh", "accountId"} {
		var value string
		if json.Unmarshal(record[field], &value) != nil || value == "" || strings.TrimSpace(value) != value || strings.ContainsAny(value, "\x00\r\n\t") {
			return false
		}
	}
	return true
}

func observeNativeAbsence(path string) LaunchSupport {
	if !validNativeLocalPath(path) {
		return LaunchSupportUnobserved
	}
	_, err := os.Lstat(path)
	switch {
	case err == nil:
		return LaunchSupportUnassessed
	case errors.Is(err, os.ErrNotExist):
		return LaunchSupportScoped
	default:
		return LaunchSupportUnobserved
	}
}

func validNativeLocalPath(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path && path != "/" && !strings.ContainsAny(path, "\x00\t\r\n")
}
