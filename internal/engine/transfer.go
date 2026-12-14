package engine

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/rclone/rclone/fs/hash"
	"github.com/rclone/rclone/fs/object"
	"github.com/rclone/rclone/fs/operations"
	"github.com/rclone/rclone/lib/readers"
)

func (v Volume) Open(ctx context.Context, p string) (io.ReadCloser, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	o, e := v.backend.NewObject(ctx, v.key(p, false))
	if e != nil {
		return nil, classify(ctx, e)
	}
	r, e := operations.Open(ctx, o)
	if e != nil {
		return nil, classify(ctx, e)
	}
	if v.contentEncrypted() {
		dec, err := v.cipher.DecryptData(r)
		if err != nil {
			r.Close()
			return nil, ErrIO
		}
		return dec, nil
	}
	return r, nil
}

func (v Volume) Read(ctx context.Context, p string, limit int64) ([]byte, error) {
	r, e := v.Open(ctx, p)
	if e != nil {
		return nil, e
	}
	defer r.Close()
	data, e := io.ReadAll(io.LimitReader(r, limit+1))
	if e != nil {
		return nil, classify(ctx, e)
	}
	if int64(len(data)) > limit {
		return nil, ErrIO
	}
	return data, ctx.Err()
}

func (v Volume) Sum(ctx context.Context, p string) (string, error) {
	r, e := v.Open(ctx, p)
	if e != nil {
		return "", e
	}
	defer r.Close()
	return StreamSum(ctx, r)
}

// StreamSum hashes plaintext, including decrypted streams and SAF descriptors.
func StreamSum(ctx context.Context, r io.Reader) (string, error) {
	sums, err := hash.StreamTypes(readers.NewContextReader(ctx, r), hash.NewHashSet(hash.SHA256))
	if err != nil {
		return "", classify(ctx, err)
	}
	return sums[hash.SHA256], ctx.Err()
}

type progressWriter func(int64)

func (w progressWriter) Write(b []byte) (int, error) {
	w(int64(len(b)))
	return len(b), nil
}

func TransferReader(ctx context.Context, r io.Reader, progress func(int64)) io.Reader {
	in := readers.NewContextReader(ctx, r)
	if progress != nil {
		return io.TeeReader(in, progressWriter(progress))
	}
	return in
}

// CopyHistory only writes a fresh history path in this session. rclone can
// copy the original ciphertext on the server or stream it if unsupported.
// The caller verifies the backup through both plaintext views before writing.
func (v Volume) CopyHistory(ctx context.Context, dst Volume, p string) error {
	if v.backend != dst.backend || v.cipher != dst.cipher || v.local != "" || v.key(p, false) == dst.key(p, false) {
		return ErrUnsafe
	}
	src, err := v.backend.NewObject(ctx, v.key(p, false))
	if err != nil {
		return classify(ctx, err)
	}
	_, err = operations.Copy(ctx, dst.backend, nil, dst.key(p, false), src)
	return classify(ctx, err)
}

func (v Volume) Put(ctx context.Context, p string, in io.Reader, size int64, when time.Time, progress func(int64)) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	name := v.key(p, false)
	in = TransferReader(ctx, in, progress)
	if v.local != "" {
		return v.putLocal(ctx, name, in, size, when)
	}
	if v.contentEncrypted() {
		var e error
		in, e = v.cipher.EncryptData(in)
		if e != nil {
			return ErrIO
		}
		size = v.cipher.EncryptedSize(size)
	}
	src := object.NewStaticObjectInfo(name, when, size, true, nil, nil)
	_, e := v.backend.Put(ctx, in, src)
	return classify(ctx, e)
}

func (v Volume) putLocal(ctx context.Context, name string, in io.Reader, size int64, when time.Time) error {
	root, e := os.OpenRoot(v.local)
	if e != nil {
		return ErrIO
	}
	defer root.Close()
	dst := filepath.FromSlash(name)
	dir := filepath.Dir(dst)
	if e = root.MkdirAll(dir, 0700); e != nil {
		return ErrIO
	}
	tmp := filepath.Join(dir, ".vela-part-"+randomID())
	f, e := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return ErrIO
	}
	defer root.Remove(tmp)
	n, e := io.Copy(f, in)
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil || closeErr != nil || n != size {
		return ErrIO
	}
	if e = root.Chtimes(tmp, when, when); e != nil {
		return ErrIO
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	return classify(ctx, root.Rename(tmp, dst))
}

func (v Volume) Remove(ctx context.Context, p string) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	o, e := v.backend.NewObject(ctx, v.key(p, false))
	if e != nil {
		return classify(ctx, e)
	}
	return classify(ctx, o.Remove(ctx))
}
