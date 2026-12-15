package engine

import (
	"errors"
	"testing"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/lib/oauthutil"
)

// rclone's shared Google client is being retired, so a new Drive connection
// must name its own client before any browser opens.
func TestDriveLoginNeedsOwnClient(t *testing.T) {
	old := oauthutil.OpenURL
	defer func() { oauthutil.OpenURL = old }()
	oauthutil.OpenURL = func(string) error {
		t.Fatal("opened a browser without a client")
		return nil
	}
	for _, opts := range []LoginOptions{{}, {FullDriveAccess: true}, {ClientID: "id"}, {ClientSecret: "secret"}} {
		if p, err := Authorize(t.Context(), "drive", "Cloud", opts, nil); !errors.Is(err, ErrClient) || p != nil {
			t.Fatalf("%+v: %v", opts, err)
		}
	}
	if _, err := Authorize(t.Context(), "dropbox", "Cloud", LoginOptions{ClientID: "id"}, nil); !errors.Is(err, ErrClient) {
		t.Fatal("accepted a client ID without its secret", err)
	}
}

// Every cloud Vela offers, and the local disk and crypt layer it syncs
// through, has its rclone backend built in.
func TestBackendsBuiltIn(t *testing.T) {
	for _, kind := range []string{"drive", "onedrive", "dropbox", "s3", "webdav", "local", "crypt"} {
		if _, err := fs.Find(kind); err != nil {
			t.Error(kind, err)
		}
	}
}
