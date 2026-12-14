//go:build darwin || linux

package inference

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeLocalEmptyPiState057(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	private := filepath.Join(root, "pi-controlled")
	if err := os.Mkdir(private, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"auth.json", "models-store.json"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(private, name)
			config := NativeLocalConfiguration{PrivateDirectories: []string{private}, EmptyPiStateFiles: []string{path}}
			if got := observeNativeLocalConfiguration(config); got != LaunchSupportScoped {
				t.Fatal("an absent isolated Pi file was refused")
			}
			for _, tc := range []struct {
				body string
				want LaunchSupport
			}{{"{}", LaunchSupportScoped}, {"[]", LaunchSupportUnassessed}, {"unexpected alternate input", LaunchSupportUnassessed}} {
				if err := os.WriteFile(path, []byte(tc.body), 0600); err != nil {
					t.Fatal(err)
				}
				if got := observeNativeLocalConfiguration(config); got != tc.want {
					t.Fatalf("isolated placeholder support=%s want=%s", got, tc.want)
				}
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(root, "missing"), path); err != nil {
				t.Fatal(err)
			}
			if got := observeNativeLocalConfiguration(config); got != LaunchSupportUnassessed {
				t.Fatal("a dangling alternate credential source was treated as absent")
			}
		})
	}
}

func TestNativePiSubscriptionSlot057(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "auth.json")
	config := NativeLocalConfiguration{PrivateDirectories: []string{root}, PiSubscriptionFile: path}
	if got := observeNativeLocalConfiguration(config); got != LaunchSupportUnassessed {
		t.Fatal("missing subscription slot received scoped support")
	}
	const valid = `{"openai-codex":{"type":"oauth","access":"dummy-access","refresh":"dummy-refresh","expires":1,"accountId":"fixture"}}`
	for _, tc := range []struct {
		name, body string
		want       LaunchSupport
	}{
		{"refreshable", valid, LaunchSupportScoped},
		{"rotated", strings.ReplaceAll(valid, "dummy-", "rotated-"), LaunchSupportScoped},
		{"api-key-command", `{"openai-codex":{"type":"api_key","key":"!echo sentinel"}}`, LaunchSupportUnassessed},
		{"extra-provider", valid[:len(valid)-1] + `,"other":{}}`, LaunchSupportUnassessed},
		{"other-provider", strings.ReplaceAll(valid, "openai-codex", "openai"), LaunchSupportUnassessed},
		{"absent-refresh", strings.ReplaceAll(valid, "dummy-refresh", ""), LaunchSupportUnassessed},
		{"unknown-field", strings.ReplaceAll(valid, "accountId", "extra"), LaunchSupportUnassessed},
		{"too-large", strings.Repeat(" ", (64<<10)+1), LaunchSupportUnassessed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.body), 0600); err != nil {
				t.Fatal(err)
			}
			if got := observeNativeLocalConfiguration(config); got != tc.want {
				t.Fatalf("support=%s want=%s", got, tc.want)
			}
		})
	}
	if err = os.WriteFile(path, []byte(valid), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Link(path, filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	if got := observeNativeLocalConfiguration(config); got != LaunchSupportUnassessed {
		t.Fatal("linked auth slot received scoped support")
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(filepath.Join(root, "linked"), path); err != nil {
		t.Fatal(err)
	}
	if got := observeNativeLocalConfiguration(config); got != LaunchSupportUnassessed {
		t.Fatal("symlink auth slot received scoped support")
	}
}

func TestNativeLocalConfiguration057(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	private := filepath.Join(root, "controlled")
	if err := os.Mkdir(private, 0700); err != nil {
		t.Fatal(err)
	}
	absent := filepath.Join(private, "auth.json")
	config := NativeLocalConfiguration{PrivateDirectories: []string{private}, AbsentFiles: []string{absent}}
	if got := observeNativeLocalConfiguration(config); got != LaunchSupportScoped {
		t.Fatalf("expected private control directory and absence: %s", got)
	}
	if err := os.Symlink(filepath.Join(root, "unavailable"), absent); err != nil {
		t.Fatal(err)
	}
	if got := observeNativeLocalConfiguration(config); got != LaunchSupportUnassessed {
		t.Fatalf("dangling alternate configuration was treated as absent: %s", got)
	}
	if err := os.Remove(absent); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(private, 0755); err != nil {
		t.Fatal(err)
	}
	if got := observeNativeLocalConfiguration(config); got != LaunchSupportUnassessed {
		t.Fatalf("shared control directory was treated as private: %s", got)
	}
	if err := os.Remove(private); err != nil {
		t.Fatal(err)
	}
	if got := observeNativeLocalConfiguration(config); got != LaunchSupportUnobserved {
		t.Fatalf("missing control directory was treated as observed: %s", got)
	}
}
