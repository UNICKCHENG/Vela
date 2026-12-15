package engine

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/rclone/rclone/fs"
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
	var check *received
	if v.local == "" {
		t, stored, e := v.storedHash(ctx, o)
		if e != nil {
			return nil, e
		}
		h, e := hash.NewMultiHasherTypes(hash.NewHashSet(t))
		if e != nil {
			return nil, ErrIO
		}
		check = &received{h: h, t: t, stored: stored, size: o.Size()}
	}
	var r io.ReadCloser
	if r, e = operations.Open(ctx, o); e != nil {
		return nil, classify(ctx, e)
	}
	if check != nil {
		check.ReadCloser = r
		r = check
	} else {
		r = source{r, o}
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

// source is a local file being read for upload. It keeps the local
// object so a backend that needs the plaintext hash before the transfer
// can ask for it, as S3 does for MD5.
type source struct {
	io.ReadCloser
	o fs.Object
}

// upload answers Hash from the local file, which rclone hashes only when
// asked. This is what rclone copy offers a backend for a local source.
type upload struct {
	fs.ObjectInfo
	plain fs.Object
}

func (u upload) Hash(ctx context.Context, t hash.Type) (string, error) { return u.plain.Hash(ctx, t) }

// received checks the bytes the backend served, ciphertext for an
// encrypted volume, against the object's size and stored hash when they end.
type received struct {
	io.ReadCloser
	h      *hash.MultiHasher
	t      hash.Type
	stored string
	size   int64
	err    error
}

func (r *received) Read(b []byte) (int, error) {
	if r.err != nil {
		return 0, r.err
	}
	n, err := r.ReadCloser.Read(b)
	r.h.Write(b[:n])
	if err == io.EOF && !matches(r.h, r.t, r.stored, r.size) {
		err = ErrVerify
	}
	if err != nil && err != io.EOF {
		r.err = err
	}
	return n, err
}

// matches compares hashed transfer bytes with what the backend reports.
// Without a stored hash only the size is compared, as rclone does.
func matches(h *hash.MultiHasher, t hash.Type, stored string, size int64) bool {
	return (size < 0 || h.Size() == size) && (stored == "" || h.Sums()[t] == stored)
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
// operations.Copy then compares both objects' size and common stored
// hash and removes a copy that differs.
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

// Put writes p. When set, ready runs just before the new content takes
// p's place and an error from it leaves p as it was. A local file is
// renamed into place, so ready runs after the transfer. A backend commits
// as the upload ends, so there ready runs before the first byte.
func (v Volume) Put(ctx context.Context, p string, in io.Reader, size int64, when time.Time, progress func(int64), ready func() error) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	name := v.key(p, false)
	plain, _ := in.(source)
	in = TransferReader(ctx, in, progress)
	if v.local != "" {
		return v.putLocal(ctx, name, in, size, when, ready)
	}
	if ready != nil {
		if e := ready(); e != nil {
			return e
		}
	}
	if v.contentEncrypted() {
		var e error
		in, e = v.cipher.EncryptData(in)
		if e != nil {
			return ErrIO
		}
		size = v.cipher.EncryptedSize(size)
	}
	var src fs.ObjectInfo = object.NewStaticObjectInfo(name, when, size, true, nil, nil)
	// Ciphertext hashes are unknown until sent. rclone's crypt backend has
	// the same limit, and such objects are compared by modification time.
	if plain.o != nil && !v.contentEncrypted() {
		src = upload{src, plain.o}
	}
	// Hash the bytes as they are sent, then compare with what the backend
	// stored, as rclone's crypt backend does. Nothing is read back.
	t := hash.None
	if types := v.hashTypes(); len(types) > 0 {
		t = types[0]
	}
	h, e := hash.NewMultiHasherTypes(hash.NewHashSet(t))
	if e != nil {
		return ErrIO
	}
	o, e := v.backend.Put(ctx, io.TeeReader(in, h), src)
	if e != nil {
		return classify(ctx, e)
	}
	stored, e := storedSum(ctx, o, t)
	if e != nil {
		return e
	}
	if h.Size() != size || !matches(h, t, stored, o.Size()) {
		return ErrVerify
	}
	return ctx.Err()
}

// PartPrefix starts the hidden name a download writes before it renames
// the file into place.
const PartPrefix = ".vela-part-"

func (v Volume) putLocal(ctx context.Context, name string, in io.Reader, size int64, when time.Time, ready func() error) error {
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
	tmp := filepath.Join(dir, PartPrefix+randomID())
	f, e := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return ErrIO
	}
	defer root.Remove(tmp)
	n, e := io.Copy(f, in)
	if e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e == nil && (closeErr != nil || n != size) {
		e = ErrIO
	}
	if e != nil {
		return classify(ctx, e)
	}
	if e = root.Chtimes(tmp, when, when); e != nil {
		return ErrIO
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	if ready != nil {
		if e = ready(); e != nil {
			return e
		}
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
