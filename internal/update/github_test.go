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
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"vela/internal/proxy"
)

func fixture(tag, flags, arch string) []byte {
	return fmt.Appendf(nil, `{"tag_name":"%s",%s"assets":[{"name":"Vela-%s-macOS-%s.dmg","id":42,"size":4,"digest":"sha256:%x"}]}`, tag, flags, strings.TrimPrefix(tag, "v"), arch, sha256.Sum256([]byte("Vela")))
}

func TestLatest(t *testing.T) {
	for _, tt := range []struct {
		current, tag, flags, arch string
		newer, invalid            bool
	}{
		{"v0.1.9", "v0.1.10", "", "arm64", true, false},
		{"v0.2.0-rc.1", "v0.2.0", "", "arm64", true, false},
		{"v0.2.0", "v0.2.0", "", "arm64", false, false},
		{"v0.2.0", "v0.1.9", "", "arm64", false, false},
		{"v0.1.0", "v0.2.0", `"draft":true,`, "arm64", false, true},
		{"v0.1.0", "v0.2.0", `"prerelease":true,`, "arm64", false, true},
		{"v0.1.0", "v0.2.0-beta.1", "", "arm64", false, true},
		{"v0.1.0", "v0.2.0", "", "x86_64", false, true},
		{"v0.1.0", "../bad", "", "arm64", false, true},
	} {
		r, err := latest(fixture(tt.tag, tt.flags, tt.arch), tt.current, nil)
		if (r != nil) != tt.newer || errors.Is(err, ErrInvalid) != tt.invalid {
			t.Errorf("%+v: %v, %v", tt, r, err)
		}
	}
}

func TestInstaller(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS installer")
	}
	dir := t.TempDir()
	for _, body := range []string{"Vela", "Velo", "Vel", "Vela!"} {
		r, err := latest(fixture("v0.1.1", "", "arm64"), "v0.1.0", func(ctx context.Context, endpoint, accept string, out io.Writer) error {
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
			if err != nil || percent != 100 {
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
	r, err := latest(fixture("v0.1.1", "", "arm64"), "v0.1.0", func(ctx context.Context, endpoint, accept string, out io.Writer) error {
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
