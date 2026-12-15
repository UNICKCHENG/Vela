package engine

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"vela/internal/proxy"
)

// A cloud connection sends every request through the proxy chosen in
// Settings when it opens, and none when the choice is no proxy.
func TestConnectUsesProxySetting(t *testing.T) {
	const host = "s3.vela.invalid"
	var requests atomic.Int32
	// The proxy answers for the S3 endpoint, whose name never resolves, so
	// only a request sent through the proxy can succeed.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Host != host {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		requests.Add(1)
		w.Header().Set("Content-Type", "application/xml")
		fmt.Fprint(w, `<ListBucketResult><Name>bucket</Name><IsTruncated>false</IsTruncated><Contents><Key>notes.txt</Key><Size>6</Size><LastModified>2026-12-01T00:00:00.000Z</LastModified><ETag>"0"</ETag></Contents></ListBucketResult>`)
	}))
	defer server.Close()
	t.Cleanup(func() { _ = proxy.Set(proxy.Setting{}) })
	list := func() ([]Entry, error) {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		ctx = Scope(ctx, randomID())
		v, err := connect(ctx, "s3", "", map[string]string{"provider": "Other", "endpoint": "http://" + host, "region": "us-east-1", "access_key_id": "local-key", "secret_access_key": "fixture-secret", "no_check_bucket": "true", "force_path_style": "true"}, nil)
		if err != nil {
			return nil, err
		}
		defer v.Close()
		f, err := v.Folder(ctx, "bucket")
		if err != nil {
			return nil, err
		}
		return f.List(ctx, "")
	}

	custom, err := proxy.Parse(proxy.ModeCustom, server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err = proxy.Set(custom); err != nil {
		t.Fatal(err)
	}
	rows, err := list()
	if err != nil || len(rows) != 1 || rows[0].Path != "notes.txt" || requests.Load() == 0 {
		t.Fatalf("custom proxy: %v %v, proxy saw %d requests", rows, err, requests.Load())
	}

	before := requests.Load()
	if err = proxy.Set(proxy.Setting{Mode: proxy.ModeDirect}); err != nil {
		t.Fatal(err)
	}
	if _, err = list(); err == nil || requests.Load() != before {
		t.Fatalf("no proxy: %v, proxy saw %d more requests", err, requests.Load()-before)
	}
}
