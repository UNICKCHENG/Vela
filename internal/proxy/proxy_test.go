package proxy

import (
	"cmp"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
)

func TestParse(t *testing.T) {
	for _, tc := range []struct {
		mode          Mode
		raw, url, pwd string
		err           bool
	}{
		{mode: "", raw: "ignored", url: ""},
		{mode: ModeSystem, url: ""},
		{mode: ModeDirect, raw: "http://ignored:1", url: ""},
		{mode: ModeCustom, raw: "http://127.0.0.1:7890", url: "http://127.0.0.1:7890"},
		{mode: ModeCustom, raw: " 127.0.0.1:7890 ", url: "http://127.0.0.1:7890"},
		{mode: ModeCustom, raw: "proxy.example.com:3128/", url: "http://proxy.example.com:3128"},
		{mode: ModeCustom, raw: "HTTPS://proxy.example.com:443", url: "https://proxy.example.com:443"},
		{mode: ModeCustom, raw: "socks5://127.0.0.1:1080", url: "socks5://127.0.0.1:1080"},
		{mode: ModeCustom, raw: "socks5h://[::1]:1080", url: "socks5h://[::1]:1080"},
		{mode: ModeCustom, raw: "http://alice:s3cr%40t@proxy.example.com:8080", url: "http://alice@proxy.example.com:8080", pwd: "s3cr@t"},
		{mode: ModeCustom, raw: "http://alice@proxy.example.com:8080", url: "http://alice@proxy.example.com:8080"},
		{mode: ModeCustom, raw: "", err: true},
		{mode: ModeCustom, raw: "ftp://proxy.example.com:21", err: true},
		{mode: ModeCustom, raw: "socks4://127.0.0.1:1080", err: true},
		{mode: ModeCustom, raw: "http://proxy.example.com", err: true},
		{mode: ModeCustom, raw: "127.0.0.1", err: true},
		{mode: ModeCustom, raw: "127.0.0.1:0", err: true},
		{mode: ModeCustom, raw: "127.0.0.1:70000", err: true},
		{mode: ModeCustom, raw: "http://:8080", err: true},
		{mode: ModeCustom, raw: "http://proxy.example.com:8080/proxy.pac", err: true},
		{mode: ModeCustom, raw: "http://proxy.example.com:8080?a=1", err: true},
		{mode: "pac", raw: "http://proxy.example.com:8080", err: true},
	} {
		s, err := Parse(tc.mode, tc.raw)
		if tc.err {
			if !errors.Is(err, ErrInvalid) {
				t.Errorf("Parse(%q, %q) = %+v, %v; want ErrInvalid", tc.mode, tc.raw, s, err)
			}
			continue
		}
		want := tc.mode
		if want == "" {
			want = ModeSystem
		}
		if err != nil || s.Mode != want || s.URL != tc.url || s.Password != tc.pwd {
			t.Errorf("Parse(%q, %q) = %+v, %v; want %s %q %q", tc.mode, tc.raw, s, err, want, tc.url, tc.pwd)
		}
	}
}

// use sets s for one test, leaving the setting unset for a zero s, and
// replaces the system's settings with sys.
func use(t *testing.T, s Setting, sys string) (asked *[]string) {
	t.Helper()
	asked = new([]string)
	saved := system
	system = func(target *url.URL) *url.URL {
		*asked = append(*asked, target.String())
		if sys == "" {
			return nil
		}
		u, _ := url.Parse(sys)
		return u
	}
	t.Cleanup(func() { system = saved; current.Store(nil) })
	if s == (Setting{}) {
		current.Store(nil)
	} else if err := Set(s); err != nil {
		t.Fatal(err)
	}
	return asked
}

func proxyFor(raw string) string {
	u, _ := url.Parse(raw)
	if p := For(u); p != nil {
		return p.String()
	}
	return ""
}

func TestFor(t *testing.T) {
	custom, err := Parse(ModeCustom, "http://alice:pw@proxy.example.com:8080")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		setting Setting
		want    string
		asks    int
	}{
		{"unset", Setting{}, "http://system.example.com:3128", 1},
		{"empty", Setting{URL: "http://ignored:1"}, "http://system.example.com:3128", 1},
		{"system", Setting{Mode: ModeSystem}, "http://system.example.com:3128", 1},
		{"direct", Setting{Mode: ModeDirect}, "", 0},
		{"custom", custom, "http://alice:pw@proxy.example.com:8080", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asked := use(t, tc.setting, "http://system.example.com:3128")
			if got := Current().Mode; got != cmp.Or(tc.setting.Mode, ModeSystem) {
				t.Errorf("Current mode %q", got)
			}
			if got := proxyFor("https://www.googleapis.com/drive/v3/files"); got != tc.want {
				t.Errorf("For = %q, want %q", got, tc.want)
			}
			for _, local := range []string{"http://127.0.0.1:9000/bucket", "http://localhost:53682/", "http://[::1]:80/", "http://s3.localhost/"} {
				if got := proxyFor(local); got != "" {
					t.Errorf("For(%s) = %q, want direct", local, got)
				}
			}
			if len(*asked) != tc.asks {
				t.Errorf("system asked about %q, want %d questions", *asked, tc.asks)
			}
		})
	}
}

func TestSetKeepsPasswordOutOfSetting(t *testing.T) {
	use(t, Setting{Mode: ModeCustom, URL: "socks5://bob@127.0.0.2:1080", Password: "p w"}, "")
	if got := Current(); got != (Setting{Mode: ModeCustom, URL: "socks5://bob@127.0.0.2:1080", Password: "p w"}) {
		t.Errorf("Current = %+v", got)
	}
	if got := proxyFor("https://api.dropboxapi.com/"); got != "socks5://bob:p%20w@127.0.0.2:1080" {
		t.Errorf("For = %q", got)
	}
	if err := Set(Setting{Mode: ModeCustom, URL: "ftp://127.0.0.2:21"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("Set accepted an ftp proxy: %v", err)
	}
	if got := Current().URL; got != "socks5://bob@127.0.0.2:1080" {
		t.Errorf("a rejected Set changed the setting to %q", got)
	}
	if err := Set(Setting{Mode: ModeCustom, URL: "http://127.0.0.2:3128", Password: "stale"}); err != nil || Current().Password != "" || proxyFor("https://api.dropboxapi.com/") != "http://127.0.0.2:3128" {
		t.Errorf("a password without a user was kept: %+v, %v", Current(), err)
	}
	if err := Set(Setting{Mode: ModeDirect, URL: "http://127.0.0.2:1", Password: "x"}); err != nil || Current() != (Setting{Mode: ModeDirect}) {
		t.Errorf("direct kept %+v, %v", Current(), err)
	}
}

// The transport the updater uses sends its requests where the setting says.
func TestTransport(t *testing.T) {
	var seen atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Host == "updates.vela.invalid" {
			seen.Add(1)
		}
	}))
	defer server.Close()
	client := &http.Client{Transport: Transport()}
	get := func() error {
		resp, err := client.Get("http://updates.vela.invalid/latest")
		if err == nil {
			resp.Body.Close()
		}
		return err
	}
	use(t, Setting{Mode: ModeCustom, URL: server.URL}, "")
	if err := get(); err != nil || seen.Load() != 1 {
		t.Fatalf("custom: %v, proxy saw %d requests", err, seen.Load())
	}
	use(t, Setting{Mode: ModeDirect}, server.URL)
	if err := get(); err == nil || seen.Load() != 1 {
		t.Fatalf("direct: %v, proxy saw %d requests", err, seen.Load())
	}
	use(t, Setting{Mode: ModeSystem}, server.URL)
	if err := get(); err != nil || seen.Load() != 2 {
		t.Fatalf("system: %v, proxy saw %d requests", err, seen.Load())
	}
}
