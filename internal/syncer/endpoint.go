package syncer

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path"
	"strings"

	"vela/internal/engine"
)

// markerName marks a cloud folder as Vela's. The marker holds the folder's
// ID and encryption mode in the clear, so a device can tell how to open
// the folder before it has the password. An encrypted folder also holds a
// copy of it under the same name in its crypt tree, an ordinary file that
// reads back only with the right password.
const markerName = ".vela.json"

type marker struct{ ID, Mode string }

// endpoint is one run's view of a task's two folders, each an rclone Fs.
type endpoint struct {
	// disk opened local and the local history. It is nil on Android.
	disk, cloud *engine.Remote
	local       engine.Folder
	// root is the cloud folder as stored, with the marker. data is the
	// synced tree in it: root itself, or rclone's crypt over root.
	root, data engine.Folder
	key        *engine.Key
	remote     string
	marker     marker
	create     bool
}

func (ep endpoint) close() {
	if ep.cloud != nil {
		ep.cloud.Close()
	}
	if ep.disk != nil {
		ep.disk.Close()
	}
}

// history opens the cloud history of one run, or with run empty the
// folder that holds every run. The previous versions of a run's files
// move there on the server.
func (ep endpoint) history(ctx context.Context, run string) (engine.Folder, error) {
	top := path.Join(path.Dir(ep.remote), ".vela-history")
	if ep.key == nil {
		return ep.cloud.Folder(ctx, path.Join(top, digest(ep.remote)[:16], run))
	}
	return ep.cloud.Encrypted(ctx, path.Join(top, ep.marker.ID), run, *ep.key)
}

func (m marker) valid() bool {
	if len(m.ID) != 32 {
		return false
	}
	if _, err := hex.DecodeString(m.ID); err != nil {
		return false
	}
	return m.Mode == "" || engine.ValidCryptMode(m.Mode)
}

// readMarker reads the marker in v. A missing one and one that does not
// decrypt keep their errors.
func readMarker(ctx context.Context, v engine.Folder) (marker, error) {
	var m marker
	b, e := v.Read(ctx, markerName, 1024)
	if errors.Is(e, missing) || errors.Is(e, engine.ErrDecrypt) {
		return marker{}, e
	}
	if e != nil || json.Unmarshal(b, &m) != nil || !m.valid() {
		return marker{}, errReadMarker
	}
	return m, nil
}

func inspect(ctx context.Context, root engine.Folder) (marker, bool, error) {
	rows, e := root.List(ctx, "")
	if e != nil {
		return marker{}, false, e
	}
	for _, r := range rows {
		if r.Path == markerName {
			if r.IsDir || r.Skip || r.Size > 1024 {
				return marker{}, false, errBadMarker
			}
			m, err := readMarker(ctx, root)
			return m, false, err
		}
	}
	return marker{}, len(rows) == 0, nil
}

func (c client) open(ctx context.Context, s Spec, secret string, expected marker) (ep endpoint, err error) {
	ep.remote = s.Remote
	if ep.cloud, err = c.Open(ctx, s.Cloud); err != nil {
		return ep, err
	}
	defer func() {
		if err != nil {
			ep.close()
		}
	}()
	if ep.root, err = ep.cloud.Folder(ctx, s.Remote); err != nil {
		return ep, err
	}
	ep.data = ep.root
	if ep.disk, ep.local, err = openLocal(ctx, s.Local); err != nil {
		return ep, err
	}
	m, empty, e := inspect(ctx, ep.root)
	if e != nil {
		if !errors.Is(e, missing) || expected.ID != "" || s.Direction == "down" || s.FromCloud {
			return ep, e
		}
		empty = true
	}
	if expected.ID == "" {
		top, e := ep.cloud.Folder(ctx, "")
		if e != nil {
			return ep, e
		}
		for parent := path.Dir(s.Remote); parent != "."; parent = path.Dir(parent) {
			rows, err := top.List(ctx, parent)
			if err != nil && !errors.Is(err, missing) {
				return ep, err
			}
			for _, r := range rows {
				if path.Base(r.Path) == markerName {
					return ep, errManagedParent
				}
			}
		}
	} else if expected != m {
		return ep, errCloudChanged
	}
	if m.ID != "" {
		if s.Crypt != m.Mode {
			return ep, errCryptMismatch
		}
	} else {
		if s.Crypt != "" {
			if !empty {
				return ep, errNotEmpty
			}
			if s.Direction == "down" || s.FromCloud {
				return ep, errNoRecovery
			}
		}
		ep.create = s.Direction != "down"
		m = marker{Mode: s.Crypt}
	}
	ep.marker = m
	if s.Crypt == "" {
		return ep, nil
	}
	if secret == "" || strings.ContainsAny(secret, "\r\n\x00") {
		return ep, errPassword
	}
	k, e := engine.NewKey(secret, s.Crypt)
	if e != nil {
		return ep, e
	}
	ep.key = &k
	if ep.create && ep.root.IsBucketRoot() {
		return ep, errBucketHistory
	}
	// rclone's crypt leaves the marker in the clear, a name it cannot
	// decrypt, out of every listing.
	if ep.data, e = ep.cloud.Encrypted(ctx, s.Remote, "", k); e != nil {
		return ep, e
	}
	if ep.create {
		return ep, nil
	}
	copied, e := readMarker(ctx, ep.data)
	if errors.Is(e, missing) {
		// A run that stopped between the two markers left a folder that
		// holds only the one in the clear. The next run writes the other.
		rows, e := ep.root.List(ctx, "")
		if e != nil {
			return ep, e
		}
		if len(rows) == 1 {
			ep.create = s.Direction != "down"
			return ep, nil
		}
	}
	if e == nil && copied != m || errors.Is(e, missing) || errors.Is(e, engine.ErrDecrypt) {
		return ep, wrongPassword
	}
	return ep, e
}

func writeNew(ctx context.Context, v engine.Folder, p string, b []byte) error {
	if _, e := v.Stat(ctx, p); !errors.Is(e, missing) {
		return engine.ErrUnsafe
	}
	if e := v.Write(ctx, p, b); e != nil {
		return e
	}
	got, e := v.Read(ctx, p, int64(len(b)))
	if e != nil || !bytes.Equal(got, b) {
		return engine.ErrIO
	}
	return nil
}

// initialize marks the cloud folder as Vela's, with id unless a run that
// stopped part way already wrote the marker in the clear. That one comes
// first, then an encrypted folder's copy in its crypt tree.
func (ep *endpoint) initialize(ctx context.Context, id string) error {
	m := ep.marker
	if m.ID == "" {
		m.ID = id
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if ep.marker.ID == "" {
		if err = writeNew(ctx, ep.root, markerName, b); err != nil {
			return err
		}
	}
	if ep.key != nil {
		if err = writeNew(ctx, ep.data, markerName, b); err != nil {
			return err
		}
	}
	ep.marker = m
	ep.create = false
	return nil
}
