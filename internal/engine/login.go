package engine

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/rclone/rclone/backend/webdav/api"
	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config/configmap"
	"github.com/rclone/rclone/fs/config/obscure"
	"github.com/rclone/rclone/lib/oauthutil"

	"vela/internal/l10n"
)

var (
	ErrLogin    = l10n.New("loginFailed", "authorization did not finish")
	ErrEndpoint = l10n.New("badEndpoint", "enter a valid HTTPS endpoint")
	ErrS3       = l10n.New("needS3", "enter a connection name, region and access key")
	ErrServer   = l10n.New("badServer", "enter an HTTPS server address; HTTP only on the local network")
	// Why a WebDAV server did not list its root when the connection was added.
	ErrSignIn      = l10n.New("serverSignIn", "the server rejected the username or password")
	ErrUnreachable = l10n.New("serverUnreachable", "cannot reach the server")
	ErrCertificate = l10n.New("serverCertificate", "the server's certificate is not trusted")
	ErrNotWebDAV   = l10n.New("notWebDAV", "no WebDAV folder at this address")
	// rclone's shared Google client "will stop working during 2026", so a new
	// Drive connection always brings its own OAuth client.
	ErrClient = l10n.New("clientPair", "enter both the client ID and client secret")
	// rclone uses a single localhost callback port and one active OAuth flow.
	loginMu sync.Mutex
)

func S3Profile(name, region, key, secret, endpoint string, compatible bool) (Profiles, error) {
	name, region, key, endpoint = strings.TrimSpace(name), strings.TrimSpace(region), strings.TrimSpace(key), strings.TrimSpace(endpoint)
	m := map[string]string{"type": "s3", "provider": "AWS", "region": region, "access_key_id": key, "secret_access_key": secret}
	if compatible {
		u, err := url.Parse(endpoint)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return nil, ErrEndpoint
		}
		m["provider"] = "Other"
		m["endpoint"] = strings.TrimRight(endpoint, "/")
		m["force_path_style"] = "true"
	}
	if !ValidName(name) || region == "" || key == "" || strings.TrimSpace(secret) == "" {
		return nil, ErrS3
	}
	return Profiles{name: m}, nil
}

// WebDAVProfile is an rclone webdav remote, with pass obscured as rclone
// config stores it.
func WebDAVProfile(name, rawURL, vendor, user, pass string) (Profiles, error) {
	name, user, rawURL = strings.TrimSpace(name), strings.TrimSpace(user), strings.TrimSpace(rawURL)
	if rawURL != "" && !strings.Contains(rawURL, "://") {
		rawURL = "https://" + rawURL
	}
	u, err := webdavURL(rawURL)
	if err != nil {
		return nil, err
	}
	if !ValidName(name) || !webdavVendor(vendor) {
		return nil, ErrConfig
	}
	m := map[string]string{"type": "webdav", "url": u, "vendor": vendor}
	if user != "" {
		m["user"] = user
	}
	if pass != "" {
		if m["pass"], err = obscure.Obscure(pass); err != nil {
			return nil, ErrIO
		}
	}
	return Profiles{name: m}, nil
}

// Check connects to each account in p and lists its root, as rclone lsd
// does, so a mistyped address or password shows before the account is saved.
func Check(ctx context.Context, p Profiles) error {
	ctx = Scope(ctx, randomID())
	defer EndScope(ctx)
	for _, values := range p {
		r, err := connect(ctx, values["type"], "", values, nil)
		if err != nil {
			return err
		}
		f, err := r.open(ctx, r.name, "")
		if err == nil {
			_, err = f.List(ctx, "")
		}
		if err = unreachable(ctx, err); err != nil {
			return err
		}
	}
	return nil
}

// unreachable tells why a server did not list a folder, from the HTTP
// status rclone's webdav backend reports or the error of the connection.
func unreachable(ctx context.Context, err error) error {
	var status *api.Error
	var cert *tls.CertificateVerificationError
	var conn *url.Error
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err == nil:
		return nil
	case errors.As(err, &status) && (status.StatusCode == http.StatusUnauthorized || status.StatusCode == http.StatusForbidden):
		return ErrSignIn
	case errors.As(err, &cert):
		return ErrCertificate
	case errors.As(err, &conn):
		return ErrUnreachable
	}
	return ErrNotWebDAV
}

// webdavURL checks a WebDAV server address and returns it without a
// trailing slash. Credentials travel in the clear over plain HTTP, so it
// is accepted only for a server on the local network.
func webdavURL(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", ErrServer
	}
	if u.Scheme == "https" || u.Scheme == "http" && local(u.Hostname()) {
		return raw, nil
	}
	return "", ErrServer
}

// local reports a host on this device or the local network: a loopback,
// private or link-local address, or a multicast DNS name.
func local(host string) bool {
	host = strings.ToLower(host)
	if host == "localhost" || strings.HasSuffix(host, ".local") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

// webdavVendor reports a vendor rclone's webdav backend lists, or none,
// which rclone reads as "other".
func webdavVendor(vendor string) bool {
	if vendor == "" {
		return true
	}
	ri, err := fs.Find("webdav")
	if err != nil {
		return false
	}
	for _, o := range ri.Options {
		if o.Name == "vendor" {
			return slices.ContainsFunc(o.Examples, func(e fs.OptionExample) bool { return e.Value == vendor })
		}
	}
	return false
}

type DriveChoice struct{ ID, Label string }
type ChooseDrive func(context.Context, []DriveChoice) (string, error)

type LoginOptions struct {
	ClientID, ClientSecret string
	FullDriveAccess        bool
}

// rclone's Drive scope editor writes a package-global OAuth config that is
// also read by active transfers. Scope only this login's copy instead.
func driveLogin(reg *fs.RegInfo, scope string) *fs.RegInfo {
	local := *reg
	local.Config = func(ctx context.Context, name string, m configmap.Mapper, in fs.ConfigIn) (*fs.ConfigOut, error) {
		out, err := reg.Config(ctx, name, m, in)
		if err != nil || out == nil || out.OAuth == nil {
			return out, err
		}
		opts, ok := out.OAuth.(*oauthutil.Options)
		if !ok || opts.OAuth2Config == nil {
			return nil, ErrConfig
		}
		auth, cfg := *opts, *opts.OAuth2Config
		cfg.Scopes = []string{"https://www.googleapis.com/auth/" + scope}
		auth.OAuth2Config = &cfg
		out.OAuth = &auth
		return out, nil
	}
	return &local
}

// Authorize uses rclone's own browser, loopback callback, token exchange and
// drive discovery. Changes stay in memory until the user completes the flow.
func Authorize(ctx context.Context, kind, name string, opts LoginOptions, choose ChooseDrive) (Profiles, error) {
	if !ValidName(name) || (kind != "drive" && kind != "onedrive" && kind != "dropbox") {
		return nil, ErrConfig
	}
	if (opts.ClientID == "") != (opts.ClientSecret == "") || kind == "drive" && opts.ClientID == "" {
		return nil, ErrClient
	}
	if !loginMu.TryLock() {
		return nil, ErrLogin
	}
	defer loginMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	values := configmap.Simple{"type": kind}
	if opts.ClientID != "" {
		values["client_id"] = opts.ClientID
		values["client_secret"] = opts.ClientSecret
	}
	if kind == "drive" {
		values["scope"] = "drive.file"
		if opts.FullDriveAccess {
			values["scope"] = "drive"
		}
	}
	reg, m, err := options(kind, values, values.Set)
	if err != nil {
		return nil, err
	}
	// Leave config_shared_client_id unanswered so the shared client can never be chosen.
	answers := configmap.Simple{"config_is_local": "true", "config_type": "onedrive", "config_drive_ok": "true", "config_change_team_drive": "false"}
	in := fs.ConfigIn{}
	if kind == "drive" {
		reg = driveLogin(reg, values["scope"])
		in.State = "client_id"
	}
	ctx = withProxy(Scope(ctx, randomID()), kind, values)
	for {
		out, err := fs.BackendConfig(ctx, name, m, reg, answers, in)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil || out != nil && out.Error != "" {
			return nil, ErrLogin
		}
		if out == nil || out.State == "" {
			break
		}
		if kind != "onedrive" || out.Option == nil || out.Option.Name != "config_driveid" || len(out.Option.Examples) == 0 {
			return nil, ErrLogin
		}
		drives := make([]DriveChoice, 0, len(out.Option.Examples))
		for _, opt := range out.Option.Examples {
			drives = append(drives, DriveChoice{ID: opt.Value, Label: opt.Help})
		}
		id := drives[0].ID
		if len(drives) > 1 {
			if choose == nil {
				return nil, ErrLogin
			}
			id, err = choose(ctx, drives)
			if err != nil {
				return nil, err
			}
		}
		in = fs.ConfigIn{State: out.State, Result: id}
	}
	if values["token"] == "" || kind == "onedrive" && (values["drive_id"] == "" || values["drive_type"] == "") {
		return nil, ErrLogin
	}
	return Profiles{name: values}, nil
}
