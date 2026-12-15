package update

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"vela/internal/proxy"
)

func fixture(tag, flags, suffix string) []byte {
	return fmt.Appendf(nil, `{"tag_name":"%s",%s"assets":[{"name":"Vela-%s-%s","id":42,"size":4,"digest":"sha256:%x"}]}`, tag, flags, strings.TrimPrefix(tag, "v"), suffix, sha256.Sum256([]byte("Vela")))
}

const mac, windows, windowsARM = "macOS-arm64.dmg", "Windows-x64.exe", "Windows-arm64.exe"

func TestLatest(t *testing.T) {
	for _, tt := range []struct {
		current, tag, flags, asset, platform string
		newer, invalid                       bool
	}{
		{"v0.1.9", "v0.1.10", "", mac, "darwin/arm64", true, false},
		{"v0.2.0-rc.1", "v0.2.0", "", mac, "darwin/arm64", true, false},
		{"v0.2.0", "v0.2.0", "", mac, "darwin/arm64", false, false},
		{"v0.2.0", "v0.1.9", "", mac, "darwin/arm64", false, false},
		{"v0.1.0", "v0.2.0", `"draft":true,`, mac, "darwin/arm64", false, true},
		{"v0.1.0", "v0.2.0", `"prerelease":true,`, mac, "darwin/arm64", false, true},
		{"v0.1.0", "v0.2.0-beta.1", "", mac, "darwin/arm64", false, true},
		{"v0.1.0", "v0.2.0", "", "macOS-x86_64.dmg", "darwin/arm64", false, true},
		{"v0.1.0", "../bad", "", mac, "darwin/arm64", false, true},
		{"v0.1.0", "v0.2.0", "", windows, "windows/amd64", true, false},
		{"v0.1.0", "v0.2.0", "", windows, "linux/amd64", false, true},
		{"v0.1.0", "v0.2.0", "", windowsARM, "windows/arm64", true, false},
		{"v0.1.0", "v0.2.0", "", windows, "windows/arm64", false, true},
	} {
		r, err := latest(fixture(tt.tag, tt.flags, tt.asset), tt.current, tt.platform, nil)
		if (r != nil) != tt.newer || errors.Is(err, ErrInvalid) != tt.invalid {
			t.Errorf("%+v: %v, %v", tt, r, err)
		}
	}
}

func TestInstaller(t *testing.T) {
	dir := t.TempDir()
	for _, body := range []string{"Vela", "Velo", "Vel", "Vela!"} {
		r, err := latest(fixture("v0.1.1", "", windows), "v0.1.0", "windows/amd64", func(ctx context.Context, endpoint, accept string, out io.Writer) error {
			if endpoint != api+"assets/42" || accept != "application/octet-stream" {
				t.Fatal(endpoint, accept)
			}
			_, err := io.WriteString(out, body)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		var percent int
		path, err := r.Download(t.Context(), dir, func(p int) { percent = p })
		if body == "Vela" {
			if err != nil || percent != 100 || filepath.Base(path) != "Vela.exe" {
				t.Fatal(err, percent)
			}
			if err = os.Remove(path); err != nil {
				t.Fatal(err)
			}
		} else if !errors.Is(err, ErrInvalid) || path != "" {
			t.Fatal(body, path, err)
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) > 0 {
			t.Fatal(files, err)
		}
	}
}

func TestPublishedInstaller(t *testing.T) {
	if os.Getenv("VELA_TEST_RELEASE") != "1" {
		t.Skip("opt in to download the current GitHub release")
	}
	r, err := Latest(t.Context(), "v0.0.0")
	if err != nil || r == nil {
		t.Fatal(r, err)
	}
	path, err := r.Download(t.Context(), t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("Verified", r.Version, path)
}

func TestCancelDownload(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r, err := latest(fixture("v0.1.1", "", mac), "v0.1.0", "darwin/arm64", func(ctx context.Context, endpoint, accept string, out io.Writer) error {
		if _, err := io.WriteString(out, "V"); err != nil {
			return err
		}
		return ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	_, err = r.Download(ctx, dir, func(percent int) { cancel() })
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}

// Release checks go through the proxy chosen in Settings.
func TestReleaseCheckUsesProxy(t *testing.T) {
	var tunnels atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect && r.Host == "api.github.com:443" {
			tunnels.Add(1)
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	custom, err := proxy.Parse(proxy.ModeCustom, server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err = proxy.Set(custom); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = proxy.Set(proxy.Setting{}) })
	if err = public(t.Context(), api+"latest", "application/json", io.Discard); err == nil || tunnels.Load() != 1 {
		t.Fatalf("%v, proxy opened %d tunnels", err, tunnels.Load())
	}
}
