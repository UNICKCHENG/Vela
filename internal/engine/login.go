package engine

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config/configmap"
)

var (
	ErrLogin    = errors.New("授权未完成，请重试或导入已有连接。")
	ErrEndpoint = errors.New("请填写有效的 HTTPS 服务地址。")
	ErrS3       = errors.New("请填写连接名称、区域和访问密钥。")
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

// Authorize uses rclone's own browser, loopback callback, token exchange and
// drive discovery. Changes stay in memory until the user completes the flow.
func Authorize(ctx context.Context, kind, name, clientID, clientSecret string, choose ChooseDrive) (Profiles, error) {
	if !ValidName(name) || (kind != "drive" && kind != "onedrive" && kind != "dropbox") {
		return nil, ErrConfig
	}
	if !loginMu.TryLock() {
		return nil, ErrLogin
	}
	defer loginMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	values := configmap.Simple{"type": kind}
	if clientID != "" || clientSecret != "" {
		if clientID == "" || clientSecret == "" {
			return nil, ErrConfig
		}
		values["client_id"] = clientID
		values["client_secret"] = clientSecret
	}
	reg, m, err := options(kind, values, values.Set)
	if err != nil {
		return nil, err
	}
	answers := configmap.Simple{"config_is_local": "true", "config_type": "onedrive", "config_drive_ok": "true", "config_change_team_drive": "false", "config_shared_client_id": "true"}
	in := fs.ConfigIn{}
	if kind == "drive" {
		// We use Drive's default full scope. Skip its scope editor, which
		// mutates the shared backend config also used by active transfers.
		in.State = "client_id"
	}
	ctx = Scope(ctx, randomID())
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
