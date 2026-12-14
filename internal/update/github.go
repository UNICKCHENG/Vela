// Package update reads Vela's stable GitHub releases and verifies macOS installers.
package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/netproxy"
	"golang.org/x/mod/semver"
)

const (
	repository = "UNICKCHENG/Vela"
	Releases   = "https://github.com/" + repository + "/releases/latest"
	api        = "repos/" + repository + "/releases/"
)

var (
	ErrAccess  = errors.New("GitHub release unavailable without repository access")
	ErrInvalid = errors.New("invalid release or installer")
)

type asset struct {
	ID           int64
	Name, Digest string
	Size         int64
}

type Release struct {
	Version string
	dmg     asset
	get     request
}

// Keep GitHub credentials in gh. Never pass a token to a release asset URL.
type request func(ctx context.Context, endpoint, accept string, out io.Writer) error

func public(ctx context.Context, endpoint, accept string, out io.Writer) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/"+endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", accept)
	client := http.Client{Transport: netproxy.Transport()}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		_, err = io.Copy(out, resp.Body)
		return err
	case http.StatusNotFound, http.StatusUnauthorized:
		return ErrAccess
	default:
		return errors.New(resp.Status)
	}
}

func authenticated(ctx context.Context, endpoint, accept string, out io.Writer) error {
	// Finder launches apps without Homebrew on PATH.
	for _, path := range []string{"/opt/homebrew/bin/gh", "/usr/local/bin/gh"} {
		if _, err := os.Stat(path); err != nil {
			continue
		}
		cmd := exec.CommandContext(ctx, path, "api", "--hostname", "github.com", "-H", "Accept: "+accept, endpoint)
		cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1")
		cmd.Stdout = out
		return cmd.Run()
	}
	return ErrAccess
}

func Latest(ctx context.Context, current string) (*Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var data bytes.Buffer
	get := request(authenticated)
	if err := get(ctx, api+"latest", "application/vnd.github+json", &data); err != nil {
		data.Reset()
		get = public
		if err := get(ctx, api+"latest", "application/vnd.github+json", &data); err != nil {
			return nil, err
		}
	}
	return latest(data.Bytes(), current, get)
}

func latest(data []byte, current string, get request) (*Release, error) {
	var r struct {
		Tag               string `json:"tag_name"`
		Draft, Prerelease bool
		Assets            []asset
	}
	if json.Unmarshal(data, &r) != nil || r.Draft || r.Prerelease || !semver.IsValid(current) ||
		!semver.IsValid(r.Tag) || semver.Canonical(r.Tag) != r.Tag || semver.Prerelease(r.Tag) != "" {
		return nil, ErrInvalid
	}
	if semver.Compare(r.Tag, current) <= 0 {
		return nil, nil
	}
	want := "Vela-" + strings.TrimPrefix(r.Tag, "v") + "-macOS-arm64.dmg"
	for _, a := range r.Assets {
		if a.Name == want && a.ID > 0 && a.Size > 0 && a.Size <= 512<<20 &&
			strings.HasPrefix(a.Digest, "sha256:") && len(a.Digest) == len("sha256:")+sha256.Size*2 {
			return &Release{Version: r.Tag, dmg: a, get: get}, nil
		}
	}
	return nil, ErrInvalid
}

// Download writes to a private staging file. Only a complete, verified disk
// image becomes visible at the final path, even if Vela quits mid-download.
func (r *Release) Download(ctx context.Context, dir string, progress func(int)) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, ".download-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	hash := sha256.New()
	dst := &download{writer: io.MultiWriter(f, hash), total: r.dmg.Size, report: progress}
	if err = r.get(ctx, fmt.Sprintf("%sassets/%d", api, r.dmg.ID), "application/octet-stream", dst); err != nil {
		return "", err
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if dst.written != dst.total || "sha256:"+hex.EncodeToString(hash.Sum(nil)) != r.dmg.Digest {
		return "", ErrInvalid
	}
	if err = f.Close(); err != nil {
		return "", err
	}
	if err = markDownload(f.Name()); err != nil {
		return "", err
	}
	// Bound the updater cache to one installer across versions.
	path := filepath.Join(dir, "Vela.dmg")
	if err = os.Rename(f.Name(), path); err != nil {
		return "", err
	}
	return path, nil
}

type download struct {
	writer         io.Writer
	total, written int64
	report         func(int)
}

func (d *download) Write(p []byte) (int, error) {
	if int64(len(p)) > d.total-d.written {
		return 0, ErrInvalid
	}
	before := d.written * 100 / d.total
	n, err := d.writer.Write(p)
	d.written += int64(n)
	if percent := d.written * 100 / d.total; percent > before && d.report != nil {
		d.report(int(percent))
	}
	return n, err
}
