package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rclone/rclone/fs/config/obscure"
	"golang.org/x/net/webdav"

	"vela/internal/proxy"
)

// A WebDAV address is HTTPS, or plain HTTP for a server on this device or
// the local network, where the password cannot cross the internet in the clear.
func TestWebDAVAddress(t *testing.T) {
	for raw, want := range map[string]string{
		"https://dav.example.com":                              "https://dav.example.com",
		" https://dav.example.com/ ":                           "https://dav.example.com",
		"https://dav.example.com/remote.php/dav/files/alice/":  "https://dav.example.com/remote.php/dav/files/alice",
		"https://dav.example.com:8443/dav":                     "https://dav.example.com:8443/dav",
		"HTTPS://dav.example.com/dav":                          "HTTPS://dav.example.com/dav",
		"http://192.168.1.20:5005/dav":                         "http://192.168.1.20:5005/dav",
		"http://10.0.0.2":                                      "http://10.0.0.2",
		"http://172.16.5.4/":                                   "http://172.16.5.4",
		"http://127.0.0.1:8080":                                "http://127.0.0.1:8080",
		"http://[::1]:8080":                                    "http://[::1]:8080",
		"http://[fd12:3456::7]/dav":                            "http://[fd12:3456::7]/dav",
		"http://[fe80::1%25en0]/dav":                           "http://[fe80::1%25en0]/dav",
		"http://169.254.10.1":                                  "http://169.254.10.1",
		"http://localhost:8080/":                               "http://localhost:8080",
		"http://nas.local/dav":                                 "http://nas.local/dav",
		"http://NAS.Local:5005":                                "http://NAS.Local:5005",
		"http://dav.example.com":                               "",
		"http://8.8.8.8/dav":                                   "",
		"http://100.64.0.1":                                    "",
		"http://nas.local.example.com":                         "",
		"http://local":                                         "",
		"https://alice:secret@dav.example.com":                 "",
		"https://alice@dav.example.com":                        "",
		"https://dav.example.com/dav?user=alice":               "",
		"https://dav.example.com/dav?":                         "",
		"https://dav.example.com/dav#files":                    "",
		"ftp://nas.local":                                      "",
		"webdav://nas.local":                                   "",
		"dav.example.com/dav":                                  "https://dav.example.com/dav",
		"https://":                                             "",
		"https:dav.example.com":                                "",
		"":                                                     "",
		"https://dav.example.com/dav\n[other]":                 "",
		"https://dav.example.com/remote.php/webdav/Shared Dir": "https://dav.example.com/remote.php/webdav/Shared Dir",
	} {
		p, err := WebDAVProfile("NAS", raw, "other", "alice", "pw")
		if want == "" {
			if !errors.Is(err, ErrServer) || p != nil {
				t.Errorf("%q: accepted, %v", raw, err)
			}
			continue
		}
		if err != nil || p["NAS"]["url"] != want {
			t.Errorf("%q: got %q, %v; want %q", raw, p["NAS"]["url"], err, want)
		}
	}
}

// The saved section is the one rclone config writes: pass obscured, which
// rclone's reveal turns back into the password.
func TestWebDAVProfile(t *testing.T) {
	const secret = " pass with spaces "
	p, err := WebDAVProfile(" NAS ", "https://cloud.example.com/remote.php/dav/files/alice/", "nextcloud", " alice ", secret)
	if err != nil {
		t.Fatal(err)
	}
	m := p["NAS"]
	if m["type"] != "webdav" || m["url"] != "https://cloud.example.com/remote.php/dav/files/alice" || m["vendor"] != "nextcloud" || m["user"] != "alice" {
		t.Fatal(m)
	}
	if m["pass"] == secret {
		t.Fatal("password saved in the clear")
	}
	if got, err := obscure.Reveal(m["pass"]); err != nil || got != secret {
		t.Fatalf("reveal: %q, %v", got, err)
	}
	if p, err = WebDAVProfile("Open", "http://nas.local", "other", "", ""); err != nil || len(p["Open"]) != 3 {
		t.Fatal("a server without sign-in", p, err)
	}
	if p, err = WebDAVProfile("Bare", " dav.example.com/dav/ ", "other", "", ""); err != nil || p["Bare"]["url"] != "https://dav.example.com/dav" {
		t.Fatal("an address without a scheme", p, err)
	}
	for _, vendor := range []string{"", "other", "nextcloud", "owncloud", "infinitescale", "fastmail", "rclone"} {
		if _, err := WebDAVProfile("NAS", "https://dav.example.com", vendor, "alice", "pw"); err != nil {
			t.Error(vendor, err)
		}
	}
	for _, name := range []string{"", "bad:name"} {
		if _, err := WebDAVProfile(name, "https://dav.example.com", "other", "alice", "pw"); !errors.Is(err, ErrConfig) {
			t.Error(name, err)
		}
	}
	if _, err := WebDAVProfile("NAS", "https://dav.example.com", "apache", "alice", "pw"); !errors.Is(err, ErrConfig) {
		t.Error("accepted a vendor rclone does not list", err)
	}
}

// An rclone.conf WebDAV remote imports under the same address rule, with
// any vendor rclone lists, and never with a command to run.
func TestImportWebDAV(t *testing.T) {
	pass := obscure.MustObscure("pw")
	conf := fmt.Sprintf(`[NAS]
type = webdav
url = http://192.168.1.2:5005/dav/
vendor = other
user = alice
pass = %[1]s

[Nextcloud]
type = webdav
url = https://cloud.example.com/remote.php/dav/files/alice
vendor = nextcloud
user = alice
pass = %[1]s

[Default]
type = webdav
url = https://dav.example.com

[SharePoint]
type = webdav
url = https://example.sharepoint.com/sites/team/Documents
vendor = sharepoint-ntlm
user = DOMAIN\alice
pass = %[1]s

[Vault]
type = crypt
remote = NAS:secure
password = %[1]s

[Token]
type = webdav
url = https://dav.example.com
vendor = other
bearer_token_command = /bin/echo token

[Socket]
type = webdav
url = https://dav.example.com
vendor = other
unix_socket = /tmp/dav.sock

[Public]
type = webdav
url = http://dav.example.com
vendor = other

[Signed]
type = webdav
url = https://alice:pw@dav.example.com
vendor = other

[Unknown]
type = webdav
url = https://dav.example.com
vendor = apache

[Missing]
type = webdav
vendor = other
`, pass)
	file := filepath.Join(t.TempDir(), "rclone.conf")
	if err := os.WriteFile(file, []byte(conf), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := ReadProfiles(file, "", false)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range p.Clouds() {
		names = append(names, c.Name)
	}
	if want := []string{"Default", "NAS", "Nextcloud", "SharePoint", "Vault"}; !slices.Equal(names, want) {
		t.Fatalf("imported %v, want %v", names, want)
	}
	if p["NAS"]["pass"] != pass {
		t.Fatal("pass changed on import")
	}
}

// Every request of a WebDAV connection goes through the proxy chosen for
// its server's address.
func TestWebDAVUsesProxySetting(t *testing.T) {
	const host = "dav.vela.invalid"
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Host != host || r.Method != "PROPFIND" {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		requests.Add(1)
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusMultiStatus)
		fmt.Fprint(w, `<?xml version="1.0"?><d:multistatus xmlns:d="DAV:">`+
			`<d:response><d:href>/dav/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`+
			`<d:response><d:href>/dav/notes.txt</d:href><d:propstat><d:prop><d:resourcetype/><d:getcontentlength>6</d:getcontentlength><d:getlastmodified>Tue, 01 Dec 2026 00:00:00 GMT</d:getlastmodified></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`+
			`</d:multistatus>`)
	}))
	defer server.Close()
	t.Cleanup(func() { _ = proxy.Set(proxy.Setting{}) })
	custom, err := proxy.Parse(proxy.ModeCustom, server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err = proxy.Set(custom); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	ctx = Scope(ctx, randomID())
	v, err := connect(ctx, "webdav", "", map[string]string{"url": "http://" + host + "/dav", "vendor": "other"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	f, err := v.Folder(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := f.List(ctx, "")
	if err != nil || len(rows) != 1 || rows[0].Path != "notes.txt" || requests.Load() == 0 {
		t.Fatalf("%v %v, proxy saw %d requests", rows, err, requests.Load())
	}
}

// Adding a WebDAV connection lists the server's root first, and says why
// it could not: the sign-in, the connection, the certificate, or no WebDAV
// folder at the address.
func TestCheckWebDAV(t *testing.T) {
	dav := &webdav.Handler{Prefix: "/dav", FileSystem: webdav.Dir(t.TempDir()), LockSystem: webdav.NewMemLS()}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch user, pass, _ := r.BasicAuth(); {
		case r.URL.Path == "/":
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		case user == "guest":
			http.Error(w, "forbidden", http.StatusForbidden)
		case user != "alice" || pass != "right":
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		default:
			dav.ServeHTTP(w, r)
		}
	}))
	defer server.Close()
	untrusted := httptest.NewUnstartedServer(dav)
	untrusted.Config.ErrorLog = log.New(io.Discard, "", 0)
	untrusted.StartTLS()
	defer untrusted.Close()
	closed := httptest.NewServer(dav)
	closed.Close()
	check := func(ctx context.Context, address, user, pass string) error {
		p, err := WebDAVProfile("NAS", address, "other", user, pass)
		if err != nil {
			t.Fatal(err)
		}
		return Check(ctx, p)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	for _, c := range []struct {
		address, user, pass string
		want                error
	}{
		{server.URL + "/dav/", "alice", "right", nil},
		{server.URL + "/dav/", "alice", "wrong", ErrSignIn},
		{server.URL + "/dav/", "", "", ErrSignIn},
		{server.URL + "/dav/", "guest", "any", ErrSignIn},
		{closed.URL + "/dav/", "alice", "right", ErrUnreachable},
		{untrusted.URL + "/dav/", "alice", "right", ErrCertificate},
		{server.URL, "alice", "right", ErrNotWebDAV},
		{server.URL + "/files/", "alice", "right", ErrNotWebDAV},
	} {
		if err := check(ctx, c.address, c.user, c.pass); !errors.Is(err, c.want) || err != nil && c.want == nil {
			t.Errorf("%s as %q: %v, want %v", c.address, c.user, err, c.want)
		}
	}
	stopped, stop := context.WithCancel(ctx)
	stop()
	if err := check(stopped, server.URL+"/dav/", "alice", "right"); !errors.Is(err, context.Canceled) {
		t.Error("a closed form still checked", err)
	}
}
