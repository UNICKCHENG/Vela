package engine

import (
	"errors"
	"testing"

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
