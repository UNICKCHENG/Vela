// Package update reads Vela's stable GitHub releases and verifies their installers.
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
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/mod/semver"

	"vela/internal/proxy"
)

const (
	repository = "UNICKCHENG/Vela"
	Releases   = "https://github.com/" + repository + "/releases/latest"
	api        = "repos/" + repository + "/releases/"
)

var ErrInvalid = errors.New("invalid release or installer")

type asset struct {
	ID           int64
	Name, Digest string
	Size         int64
}

// installer is the release asset for a platform, Vela-<version>-<suffix>,
// and the name it is downloaded to.
type installer struct{ suffix, file string }

var installers = map[string]installer{
	"darwin/arm64":  {"macOS-arm64.dmg", "Vela.dmg"},
	"windows/amd64": {"Windows-x64.exe", "Vela.exe"},
	"windows/arm64": {"Windows-arm64.exe", "Vela.exe"},
}

const platform = runtime.GOOS + "/" + runtime.GOARCH

// Supported reports whether releases include an installer for this platform.
func Supported() bool {
	_, ok := installers[platform]
	return ok
}

type Release struct {
	Version string
	asset   asset
	file    string
	get     request
}

// request fetches a GitHub API endpoint. Tests replace it with fixtures.
type request func(ctx context.Context, endpoint, accept string, out io.Writer) error

func public(ctx context.Context, endpoint, accept string, out io.Writer) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/"+endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", accept)
	client := http.Client{Transport: proxy.Transport()}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New(resp.Status)
	}
	_, err = io.Copy(out, resp.Body)
	return err
}

func Latest(ctx context.Context, current string) (*Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var data bytes.Buffer
	if err := public(ctx, api+"latest", "application/vnd.github+json", &data); err != nil {
		return nil, err
	}
	return latest(data.Bytes(), current, platform, public)
}

func latest(data []byte, current, platform string, get request) (*Release, error) {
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
	inst, ok := installers[platform]
	if !ok {
		return nil, ErrInvalid
	}
	want := "Vela-" + strings.TrimPrefix(r.Tag, "v") + "-" + inst.suffix
	for _, a := range r.Assets {
		if a.Name == want && a.ID > 0 && a.Size > 0 && a.Size <= 512<<20 &&
			strings.HasPrefix(a.Digest, "sha256:") && len(a.Digest) == len("sha256:")+sha256.Size*2 {
			return &Release{Version: r.Tag, asset: a, file: inst.file, get: get}, nil
		}
	}
	return nil, ErrInvalid
}

// Download writes to a private staging file. Only a complete, verified
// installer becomes visible at the final path, even if Vela quits mid-download.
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
	dst := &download{writer: io.MultiWriter(f, hash), total: r.asset.Size, report: progress}
	if err = r.get(ctx, fmt.Sprintf("%sassets/%d", api, r.asset.ID), "application/octet-stream", dst); err != nil {
		return "", err
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if dst.written != dst.total || "sha256:"+hex.EncodeToString(hash.Sum(nil)) != r.asset.Digest {
		return "", ErrInvalid
	}
	if err = f.Close(); err != nil {
		return "", err
	}
	if err = markDownload(f.Name()); err != nil {
		return "", err
	}
	// Bound the updater cache to one installer across versions.
	path := filepath.Join(dir, r.file)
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
