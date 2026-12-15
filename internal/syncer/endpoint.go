package syncer

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path"
	"strings"
	"time"

	"vela/internal/engine"
)

const (
	legacyLayout = 1
	rootLayout   = 2
	markerName   = ".vela.json"
)

type marker struct {
	Version  int
	ID, Mode string
	Check    string `json:",omitempty"`
}

type endpoint struct {
	local              directory
	root, data, backup engine.Volume
	marker             marker
	create             bool
	// writer is set while a run holds Service.writer. No download into
	// this local folder can then be in progress.
	writer bool
}

func (m marker) valid() bool {
	if len(m.ID) != 32 {
		return false
	}
	if _, err := hex.DecodeString(m.ID); err != nil {
		return false
	}
	switch m.Version {
	case legacyLayout:
		return m.Check == "" && (m.Mode == "" || engine.ValidCryptMode(m.Mode))
	case rootLayout:
		return m.Check != "" && engine.ValidCryptMode(m.Mode)
	}
	return false
}

func (m marker) checkText() string { return "Vela/2/" + m.ID + "/" + m.Mode }

func readMarker(ctx context.Context, root engine.Volume) (marker, error) {
	var m marker
	b, e := root.Read(ctx, markerName, 1024)
	if e != nil || json.Unmarshal(b, &m) != nil || !m.valid() {
		return marker{}, errors.New("无法读取云端恢复信息")
	}
	return m, nil
}

func inspect(ctx context.Context, root engine.Volume) (marker, bool, error) {
	rows, e := root.List(ctx, "", nil)
	if e != nil {
		return marker{}, false, e
	}
	for _, r := range rows {
		if r.Path == markerName {
			if r.IsDir || r.Skip || r.Size > 1024 {
				return marker{}, false, errors.New("云端标识异常")
			}
			m, err := readMarker(ctx, root)
			return m, false, err
		}
	}
	return marker{}, len(rows) == 0, nil
}

func (c client) open(ctx context.Context, s Spec, secret string, expected marker) (endpoint, error) {
	var ep endpoint
	cloud, e := c.Open(ctx, s.Cloud)
	if e != nil {
		return ep, e
	}
	success := false
	defer func() {
		if !success {
			cloud.Close(ctx)
		}
	}()
	ep.root = cloud.Sub(s.Remote)
	ep.data = ep.root
	ep.backup = cloud.Sub(path.Join(path.Dir(s.Remote), ".vela-history"))
	ep.local, e = openLocal(ctx, s.Local)
	if e != nil {
		return ep, e
	}
	m, empty, e := inspect(ctx, ep.root)
	if e != nil {
		if !errors.Is(e, missing) || expected.ID != "" || s.Direction == "down" || s.FromCloud {
			return ep, e
		}
		empty = true
	}
	if expected.ID == "" {
		for parent := path.Dir(s.Remote); parent != "."; parent = path.Dir(parent) {
			rows, err := cloud.List(ctx, parent, nil)
			if err != nil && !errors.Is(err, missing) {
				return ep, err
			}
			for _, r := range rows {
				if path.Base(r.Path) == markerName {
					return ep, errors.New("上层目录已由 Vela 管理，请直接选择上层目录")
				}
			}
		}
	} else if expected != m {
		return ep, errors.New("云端目录标识已变化，已停止")
	}
	if m.ID != "" {
		if s.Crypt != m.Mode {
			return ep, errors.New("云端加密设置不匹配，请重新选择目录")
		}
	} else {
		if s.Crypt != "" {
			if !empty {
				return ep, errors.New("已有文件的目录不能直接启用加密")
			}
			if s.Direction == "down" || s.FromCloud {
				return ep, errors.New("未找到加密目录恢复信息")
			}
		}
		ep.create = s.Direction != "down"
		m = marker{Version: legacyLayout}
		if s.Crypt != "" {
			m.Version = rootLayout
			m.Mode = s.Crypt
		}
	}
	ep.marker = m
	if s.Crypt == "" {
		ep.backup = ep.backup.Sub(digest(s.Remote)[:16])
	} else {
		if secret == "" || strings.ContainsAny(secret, "\r\n\x00") {
			return ep, errors.New("请输入有效的加密密码")
		}
		encrypted, e := ep.root.Encrypt(secret, s.Crypt)
		if e != nil {
			return ep, e
		}
		switch m.Version {
		case legacyLayout:
			// Never infer the layout from user names or rewrite an existing root.
			ep.data = encrypted.Sub("data")
			ep.backup = encrypted.Sub("history")
			b, e := encrypted.Read(ctx, "verify", 128)
			// With file names in the clear, a wrong key fails on the content.
			if errors.Is(e, engine.ErrVerify) {
				return ep, wrongPassword
			}
			if e != nil && !errors.Is(e, missing) {
				return ep, e
			}
			if string(b) != "Vela/1/"+m.ID {
				return ep, wrongPassword
			}
		case rootLayout:
			if ep.create && ep.root.IsBucketRoot() {
				return ep, errors.New("请选择存储桶内的子目录，以便在同一存储桶保存加密历史")
			}
			ep.data = encrypted.WithRootMarker(markerName)
			if !ep.create {
				if e = encrypted.VerifyCheck(m.Check, m.checkText()); e != nil {
					return ep, e
				}
				ep.backup, e = encrypted.EncryptedAt(ep.backup.Sub(m.ID))
				if e != nil {
					return ep, e
				}
			}
		}
	}
	success = true
	return ep, nil
}

func writeNew(ctx context.Context, v engine.Volume, p string, b []byte) error {
	if _, e := v.Stat(ctx, p); !errors.Is(e, missing) {
		return engine.ErrUnsafe
	}
	if e := v.Put(ctx, p, bytes.NewReader(b), int64(len(b)), time.Now(), nil, nil); e != nil {
		return e
	}
	got, e := v.Read(ctx, p, int64(len(b)))
	if e != nil || !bytes.Equal(got, b) {
		return engine.ErrIO
	}
	return nil
}

func (ep *endpoint) initialize(ctx context.Context, id string) error {
	m := ep.marker
	m.ID = id
	if m.Version == rootLayout {
		check, err := ep.data.SealCheck(m.checkText())
		if err != nil {
			return err
		}
		m.Check = check
		ep.backup, err = ep.data.EncryptedAt(ep.backup.Sub(id))
		if err != nil {
			return err
		}
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err = writeNew(ctx, ep.root, markerName, b); err != nil {
		return err
	}
	ep.marker = m
	ep.create = false
	return nil
}
