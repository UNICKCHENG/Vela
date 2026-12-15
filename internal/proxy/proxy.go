// Package proxy holds the proxy that Vela's connections use: the one in the
// system's settings, none, or an address the user entered.
package proxy

import (
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/netproxy"

	"vela/internal/l10n"
)

type Mode string

const (
	ModeSystem Mode = "system"
	ModeDirect Mode = "direct"
	ModeCustom Mode = "custom"
)

var ErrInvalid = l10n.New("badProxy", "enter a proxy address with a port, such as 127.0.0.1:7890")

// Setting is the user's choice. Only ModeCustom has a URL. The password
// stays out of the URL and out of JSON, so a Setting can be saved and
// shown without it.
type Setting struct {
	Mode     Mode
	URL      string
	Password string `json:"-"`
}

// Parse reads what the user chose. For ModeCustom, raw is an http, https,
// socks5 or socks5h URL with a host and port, or host:port for an HTTP
// proxy. An empty mode is ModeSystem.
func Parse(mode Mode, raw string) (Setting, error) {
	c, err := parse(mode, raw)
	if err != nil {
		return Setting{}, err
	}
	return c.Setting, nil
}

// choice is a Setting with its proxy, the custom one with its password.
type choice struct {
	Setting
	proxy *url.URL
}

func parse(mode Mode, raw string) (*choice, error) {
	switch mode {
	case "", ModeSystem:
		return &choice{Setting: Setting{Mode: ModeSystem}}, nil
	case ModeDirect:
		return &choice{Setting: Setting{Mode: ModeDirect}}, nil
	case ModeCustom:
	default:
		return nil, ErrInvalid
	}
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, ErrInvalid
	}
	if port, err := strconv.Atoi(u.Port()); err != nil || port < 1 || port > 65535 {
		return nil, ErrInvalid
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, ErrInvalid
	}
	c := &choice{Setting: Setting{Mode: ModeCustom}, proxy: &url.URL{Scheme: scheme, User: u.User, Host: u.Host}}
	c.Password, _ = u.User.Password()
	shown := *c.proxy
	if u.User != nil {
		shown.User = url.User(u.User.Username())
	}
	c.URL = shown.String()
	return c, nil
}

var current atomic.Pointer[choice]

// Set has connections made from now on use s. Connections already open
// keep their proxy. Set checks s, as it can come from a saved file. A
// password is used only with the user in the URL.
func Set(s Setting) error {
	c, err := parse(s.Mode, s.URL)
	if err != nil {
		return err
	}
	if c.proxy != nil && c.proxy.User != nil && s.Password != "" {
		c.Password = s.Password
		c.proxy.User = url.UserPassword(c.proxy.User.Username(), s.Password)
	}
	current.Store(c)
	return nil
}

// Current returns the setting in use, ModeSystem until Set is called.
func Current() Setting {
	if c := current.Load(); c != nil {
		return c.Setting
	}
	return Setting{Mode: ModeSystem}
}

// Replaced by tests.
var system = netproxy.System

// For returns the proxy for requests to target, or nil to connect
// directly. Loopback hosts are always reached directly.
func For(target *url.URL) *url.URL {
	if target == nil || loopback(target.Hostname()) {
		return nil
	}
	c := current.Load()
	switch {
	case c == nil || c.Mode == ModeSystem:
		return system(target)
	case c.Mode == ModeCustom:
		p := *c.proxy
		return &p
	}
	return nil
}

func loopback(host string) bool {
	host = strings.ToLower(host)
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Transport returns a shared transport like http.DefaultTransport that
// asks For about each request.
var Transport = sync.OnceValue(func() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = func(r *http.Request) (*url.URL, error) { return For(r.URL), nil }
	return t
})
