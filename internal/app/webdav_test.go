package app

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/net/webdav"

	"vela/internal/syncer"
)

// A WebDAV connection is added from its form only once the server lists
// its root with the username and password. A rejected password reads as such
// and saves nothing.
func TestAddWebDAV(t *testing.T) {
	root := filepath.Join(t.TempDir(), "state")
	dav := &webdav.Handler{Prefix: "/dav", FileSystem: webdav.Dir(t.TempDir()), LockSystem: webdav.NewMemLS()}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, pass, _ := r.BasicAuth(); user != "alice" || pass != "dav pass" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		dav.ServeHTTP(w, r)
	}))
	defer server.Close()
	service, err := syncer.New(filepath.Join(root, "accounts.conf"), root)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	if err = service.SetConfigPassword("", "local test only"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ tag, pass string }{{"zh-Hans", "wrong pass"}, {"en", "wrong pass"}, {"en", "dav pass"}} {
		a := newApp(service)
		a.chooseLanguage(c.tag)
		a.dialog.Set("cloud")
		tt := ui.NewTester(a.view, 930, 620)
		tt.Advance(250 * time.Millisecond)
		capture(t, "connect-options-"+c.tag, tt.Image)
		if err := tt.Click("WebDAV"); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Advance(250 * time.Millisecond)
		if err := tt.Focus("https://dav.example.com/dav"); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Type(server.URL + "/dav/")
		// The service type keeps rclone's default, then the username and password.
		tt.Key(0, ui.KeyTab)
		tt.Key(0, ui.KeyTab)
		tt.Type("alice")
		tt.Key(0, ui.KeyTab)
		tt.Type(c.pass)
		tt.Advance(250 * time.Millisecond)
		for _, label := range []string{a.tr("serverAddress"), a.tr("serviceType"), a.tr("otherService"), a.tr("username"), a.tr("serverPassword")} {
			if !tt.HasExactText(label) {
				t.Fatal(c.tag, "missing", label, tt.Texts())
			}
		}
		if c.pass == "wrong pass" {
			for _, dark := range []bool{false, true} {
				tt.SetDark(dark)
				tt.Advance(250 * time.Millisecond)
				capture(t, "webdav-form-"+c.tag+map[bool]string{false: "-light", true: "-dark"}[dark], tt.Image)
			}
		}
		if err := tt.Click(a.tr("addCloud")); err != nil {
			t.Fatal(err, tt.Texts())
		}
		done := func() bool { return tt.HasExactText(a.tr("serverSignIn")) }
		if c.pass == "dav pass" {
			done = func() bool { return a.dialog.Peek() == "" }
		}
		for deadline := time.Now().Add(15 * time.Second); !done(); {
			if time.Now().After(deadline) {
				t.Fatal(c, tt.Texts())
			}
			time.Sleep(20 * time.Millisecond)
			tt.Advance(100 * time.Millisecond)
		}
		if c.pass == "wrong pass" {
			capture(t, "webdav-rejected-"+c.tag+"-dark", tt.Image)
		}
		tt.Close()
		clouds, err := service.Clouds(t.Context())
		if want := map[string]int{"wrong pass": 0, "dav pass": 1}[c.pass]; err != nil || len(clouds) != want {
			t.Fatal(c, "connections", clouds, err)
		}
	}
	if clouds, _ := service.Clouds(t.Context()); clouds[0].Name != "WebDAV" || clouds[0].Type != "webdav" {
		t.Fatal("connection", clouds)
	}
}
