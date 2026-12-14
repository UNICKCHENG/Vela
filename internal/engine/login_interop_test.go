//go:build rcloneinterop

package engine

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config/configmap"
	"github.com/rclone/rclone/lib/oauthutil"
)

// Run rclone's real configuration state machines and loopback listener.
// Never follow a redirect to a provider or exchange a real authorization code.
func TestBrowserLogin(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/token" && r.FormValue("code") == "fixture":
			io.WriteString(w, `{"access_token":"fixture","refresh_token":"refresh","token_type":"Bearer","expires_in":3600}`)
		case strings.HasSuffix(r.URL.Path, "/me/drives"):
			io.WriteString(w, `{"value":[{"id":"first","name":"Personal","driveType":"personal"},{"id":"second","name":"Work","driveType":"business"}]}`)
		case strings.HasSuffix(r.URL.Path, "/me/drive"):
			io.WriteString(w, `{"id":"first","name":"Personal","driveType":"personal"}`)
		case strings.HasSuffix(r.URL.Path, "/drives/second/root"):
			io.WriteString(w, `{"name":"Work","parentReference":{"driveType":"business"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	browser := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	old := oauthutil.OpenURL
	defer func() { oauthutil.OpenURL = old }()
	for _, tc := range []struct {
		kind, host, scope string
		custom            bool
	}{
		{"drive", "accounts.google.com", "drive.file", false},
		{"drive", "accounts.google.com", "drive", true},
		{"drive", "accounts.google.com", "drive.file", true},
		{"drive", "accounts.google.com", "drive", false},
		{"onedrive", "login.microsoftonline.com", "", false},
		{"dropbox", "www.dropbox.com", "", false},
	} {
		label := tc.kind
		if tc.kind == "drive" {
			label += "/" + tc.scope
			if tc.custom {
				label += "/custom"
			}
		}
		t.Run(label, func(t *testing.T) {
			reg, err := fs.Find(tc.kind)
			if err != nil {
				t.Fatal(err)
			}
			original := reg.Config
			defer func() { reg.Config = original }()
			reg.Config = func(ctx context.Context, name string, m configmap.Mapper, in fs.ConfigIn) (*fs.ConfigOut, error) {
				if tc.kind == "onedrive" && in.State != "" {
					m.Set("tenant_url", server.URL)
					defer m.Set("tenant_url", "")
				}
				out, err := original(ctx, name, m, in)
				if out != nil && out.OAuth != nil {
					opts := *out.OAuth.(*oauthutil.Options)
					cfg := *opts.OAuth2Config
					if tc.kind == "drive" && (len(cfg.Scopes) != 1 || cfg.Scopes[0] != "https://www.googleapis.com/auth/drive") {
						t.Fatal("login changed rclone's shared Drive config")
					}
					cfg.TokenURL = server.URL + "/token"
					cfg.ClientID, cfg.ClientSecret = "test-id", "test-secret"
					opts.OAuth2Config = &cfg
					out.OAuth = &opts
				}
				return out, err
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			oauthutil.OpenURL = func(local string) error {
				if !strings.HasPrefix(local, "http://127.0.0.1:") {
					t.Fatal("expected a local callback")
				}
				res, err := browser.Get(local)
				if err != nil {
					t.Fatal("listener unavailable")
				}
				res.Body.Close()
				auth, err := res.Location()
				if err != nil || auth.Hostname() != tc.host || auth.Scheme != "https" {
					t.Fatal("unexpected provider redirect")
				}
				if tc.custom && auth.Query().Get("client_id") != "custom-id" {
					t.Fatal("custom client ignored")
				}
				if tc.kind == "drive" {
					scopes := auth.Query()["scope"]
					if len(scopes) != 1 || scopes[0] != "https://www.googleapis.com/auth/"+tc.scope {
						t.Fatalf("unexpected Google scopes: %v", scopes)
					}
				}
				res, err = browser.Get(strings.Replace(local, "/auth?", "/?", 1) + "&code=fixture")
				if err != nil {
					t.Fatal("no callback")
				}
				res.Body.Close()
				return nil
			}
			opts := LoginOptions{FullDriveAccess: tc.scope == "drive"}
			if tc.custom {
				opts.ClientID, opts.ClientSecret = "custom-id", "custom-secret"
			}
			p, err := Authorize(ctx, tc.kind, "Cloud", opts, func(_ context.Context, choices []DriveChoice) (string, error) {
				if len(choices) != 2 {
					t.Fatal("missing drive choices")
				}
				return choices[1].ID, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			m := p["Cloud"]
			if !supported(m, false) || !strings.Contains(m["token"], "refresh") || m["type"] != tc.kind || m["client_id"] != opts.ClientID {
				t.Fatal("invalid profile")
			}
			if m["scope"] != tc.scope {
				t.Fatalf("unexpected stored scope: %q", m["scope"])
			}
			if tc.kind == "drive" {
				const pass = "test password"
				dir := t.TempDir()
				store := Accounts{File: filepath.Join(dir, "accounts.conf")}
				if err := store.SetPassword("", pass); err != nil {
					t.Fatal(err)
				}
				if err := store.Add(p); err != nil {
					t.Fatal(err)
				}
				data, err := store.Export(nil)
				if err != nil {
					t.Fatal(err)
				}
				file := filepath.Join(dir, "rclone.conf")
				if err := os.WriteFile(file, data, 0600); err != nil {
					t.Fatal(err)
				}
				saved, err := ReadProfiles(file, pass, false)
				if err != nil || saved["Cloud"]["scope"] != tc.scope {
					t.Fatal("scope lost on reload", err)
				}
			}
			if tc.kind == "onedrive" && (m["drive_id"] != "second" || m["drive_type"] != "business") {
				t.Fatal("wrong OneDrive profile")
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	oauthutil.OpenURL = func(string) error { cancel(); return nil }
	if p, e := Authorize(ctx, "drive", "Cloud", LoginOptions{}, nil); !errors.Is(e, context.Canceled) || p != nil {
		t.Fatal("cancelled authorization returned a profile")
	}
}
