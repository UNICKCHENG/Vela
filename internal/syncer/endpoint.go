package syncer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path"
	"strings"
	"time"

	"vela/internal/engine"
)

type marker struct {
	Version  int
	ID, Mode string
}

type endpoint struct {
	local                         directory
	root, data, backup, encrypted engine.Volume
	marker                        marker
	create                        bool
}

func readMarker(ctx context.Context, root engine.Volume) (marker, error) {
	var m marker
	b, e := root.Read(ctx, ".vela.json", 1024)
	if e != nil || json.Unmarshal(b, &m) != nil || m.Version != 1 || len(m.ID) != 32 || m.Mode != "" && !engine.ValidCryptMode(m.Mode) {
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
		if r.Path == ".vela.json" {
			if r.IsDir || r.Size > 1024 {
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
	ep.backup = cloud.Sub(path.Join(path.Dir(s.Remote), ".vela-history", digest(s.Remote)[:16]))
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
				if path.Base(r.Path) == ".vela.json" {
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
		m = marker{1, "", s.Crypt}
	}
	ep.marker = m
	if s.Crypt != "" {
		if secret == "" || strings.ContainsAny(secret, "\r\n\x00") {
			return ep, errors.New("请输入有效的加密密码")
		}
		ep.encrypted, e = ep.root.Encrypt(secret, s.Crypt)
		if e != nil {
			return ep, e
		}
		ep.data = ep.encrypted.Sub("data")
		ep.backup = ep.encrypted.Sub("history")
		if m.ID != "" {
			b, e := ep.encrypted.Read(ctx, "verify", 128)
			if e != nil && !errors.Is(e, missing) {
				return ep, e
			}
			if string(b) != "Vela/1/"+m.ID {
				return ep, wrongPassword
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
	if e := v.Put(ctx, p, bytes.NewReader(b), int64(len(b)), time.Now(), nil); e != nil {
		return e
	}
	got, e := v.Read(ctx, p, int64(len(b)))
	if e != nil || !bytes.Equal(got, b) {
		return engine.ErrIO
	}
	return nil
}

func (ep endpoint) initialize(ctx context.Context, id string) error {
	if ep.marker.Mode != "" {
		if e := writeNew(ctx, ep.encrypted, "verify", []byte("Vela/1/"+id)); e != nil {
			return e
		}
	}
	m := ep.marker
	m.ID = id
	b, e := json.Marshal(m)
	if e != nil {
		return e
	}
	return writeNew(ctx, ep.root, ".vela.json", b)
}
