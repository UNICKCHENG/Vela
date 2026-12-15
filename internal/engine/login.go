package engine

import (
	"context"
	"net/url"
	"strings"
	"sync"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config/configmap"
	"github.com/rclone/rclone/lib/oauthutil"

	"vela/internal/l10n"
)

var (
	ErrLogin    = l10n.New("loginFailed", "authorization did not finish")
	ErrEndpoint = l10n.New("badEndpoint", "enter a valid HTTPS endpoint")
	ErrS3       = l10n.New("needS3", "enter a connection name, region and access key")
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
