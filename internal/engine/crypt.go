package engine

import (
	"bytes"
	"encoding/base64"
	"io"
	"strings"
)

// SealCheck uses the same rclone authenticated stream as file contents.
// Keeping the small ciphertext in the marker avoids a second object in
// the user's decrypted tree.
func (v Volume) SealCheck(text string) (string, error) {
	if !v.contentEncrypted() {
		return "", ErrConfig
	}
	r, err := v.cipher.EncryptData(strings.NewReader(text))
	if err != nil {
		return "", ErrIO
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return "", ErrIO
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

func (v Volume) VerifyCheck(encoded, text string) error {
	if !v.contentEncrypted() {
		return ErrConfig
	}
	b, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return ErrDecrypt
	}
	r, err := v.cipher.DecryptData(io.NopCloser(bytes.NewReader(b)))
	if err != nil {
		return ErrDecrypt
	}
	defer r.Close()
	plain, err := io.ReadAll(r)
	if err != nil || string(plain) != text {
		return ErrDecrypt
	}
	return nil
}

// EncryptedAt reuses the same cipher on another root of the same backend.
// CopyHistory can then use rclone's server-side copy on the original bytes.
func (v Volume) EncryptedAt(root Volume) (Volume, error) {
	if !v.contentEncrypted() || root.cipher != nil || root.backend != v.backend {
		return Volume{}, ErrUnsafe
	}
	return Volume{backend: v.backend, base: root.key("", true), cipher: v.cipher}, nil
}

// WithRootMarker requires this raw object in root listings, but keeps it
// out of the decrypted namespace. All other names must decrypt normally.
func (v Volume) WithRootMarker(name string) Volume {
	v.rootMarker = name
	return v
}
