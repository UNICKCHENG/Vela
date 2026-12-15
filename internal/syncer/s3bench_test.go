//go:build rcloneinterop && unix

package syncer

import (
	"context"
	"crypto/rand"
	"encoding/pem"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	rclonefs "github.com/rclone/rclone/fs"

	"vela/internal/engine"
)

// BenchmarkS3 syncs through rclone's S3 server behind a proxy that holds
// every request for one round trip to a distant cloud. The link is
// otherwise local, so a large file is bound by the CPU that copies and
// hashes it, not by bandwidth. Run each case once per count:
//
//	go test -tags rcloneinterop -run '^$' -bench S3 -benchtime 1x -count 3 ./internal/syncer
//
// ns/op times the approved run: scans, transfers and the verifying scan.
// review-s times the run that only scans and plans. small/rescan times a
// two-way run over the 300 synced files when nothing changed.
func BenchmarkS3(b *testing.B) {
	c := newBenchCloud(b, 50*time.Millisecond)
	for _, w := range []struct {
		name        string
		dirs, files int
		size        int64
	}{{"small", 30, 300, 8 << 10}, {"large", 1, 1, 64 << 20}} {
		fill := func(dir string) {
			buf := make([]byte, w.size)
			for i := range w.files {
				sub := filepath.Join(dir, fmt.Sprintf("d%02d", i%w.dirs))
				if err := os.MkdirAll(sub, 0700); err != nil {
					b.Fatal(err)
				}
				rand.Read(buf)
				if err := os.WriteFile(filepath.Join(sub, fmt.Sprintf("f%03d.bin", i)), buf, 0600); err != nil {
					b.Fatal(err)
				}
			}
		}
		b.Run(w.name+"/up", func(b *testing.B) {
			for range b.N {
				b.StopTimer()
				x := c.folder(b, "up")
				fill(x.Local)
				c.measure(b, x, filepath.Join(c.bucket, filepath.Base(x.Remote)), w.files, w.size)
			}
		})
		if w.name == "small" {
			b.Run(w.name+"/rescan", func(b *testing.B) {
				for range b.N {
					b.StopTimer()
					x := c.folder(b, "both")
					fill(x.Local)
					c.slow.Store(false)
					id := add(b, c.s, x, "")
					run(b, c.s, id, "", "review")
					run(b, c.s, id, c.s.Plan(id).Digest, "ok")
					c.slow.Store(true)
					c.rescan(b, id)
				}
			})
		}
		b.Run(w.name+"/down", func(b *testing.B) {
			for range b.N {
				b.StopTimer()
				// Fill the cloud at full speed, then download it to an empty folder.
				src := c.folder(b, "up")
				fill(src.Local)
				c.slow.Store(false)
				id := add(b, c.s, src, "")
				run(b, c.s, id, "", "review")
				run(b, c.s, id, c.s.Plan(id).Digest, "ok")
				if err := c.s.Remove(id); err != nil {
					b.Fatal(err)
				}
				c.slow.Store(true)
				x := c.folder(b, "down")
				x.Remote = src.Remote
				c.measure(b, x, x.Local, w.files, w.size)
			}
		})
	}
}

type benchCloud struct {
	root, bucket string
	s            *Service
	server       int
	made, making sync.Map
	slow         atomic.Bool
	requests     atomic.Int64
	lists, heads atomic.Int64
	failed       atomic.Int64
	next         int
}

func newBenchCloud(b *testing.B, latency time.Duration) *benchCloud {
	root, err := filepath.EvalSymlinks(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	c := &benchCloud{root: root, bucket: filepath.Join(root, "storage", "vela-bucket")}
	if err = os.MkdirAll(c.bucket, 0700); err != nil {
		b.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		b.Fatal(err)
	}
	addr := listener.Addr().String()
	listener.Close()
	key := randomID()
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, "rclone", "serve", "s3", filepath.Dir(c.bucket), "--addr", addr, "--auth-key", "fixture,"+key, "--config", os.DevNull)
	cmd.Env = []string{"HOME=" + root}
	if err = cmd.Start(); err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { cancel(); _ = cmd.Wait() })
	c.server = cmd.Process.Pid
	for start := time.Now(); ; {
		conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			conn.Close()
			break
		}
		if time.Since(start) > 4*time.Second {
			b.Fatal("local S3 server failed to start")
		}
		time.Sleep(30 * time.Millisecond)
	}
	backend := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: addr})
	c.slow.Store(true)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c.slow.Load() {
			time.Sleep(latency)
		}
		// rclone's S3 server writes each upload to a temporary file in a
		// real folder, and concurrent first uploads into a new folder can
		// lose one. S3 has no folders, so the first upload into each one
		// reaches the server alone, after its round trip.
		if r.Method == http.MethodPut {
			defer c.first(path.Dir(r.URL.Path))()
		}
		c.requests.Add(1)
		switch q := r.URL.Query(); {
		case r.Method == http.MethodGet && (q.Has("prefix") || q.Has("list-type")):
			c.lists.Add(1)
		case r.Method == http.MethodHead:
			c.heads.Add(1)
		}
		sw := &statusWriter{ResponseWriter: w}
		backend.ServeHTTP(sw, r)
		if sw.code >= 400 && sw.code != http.StatusNotFound {
			c.failed.Add(1)
		}
	}))
	b.Cleanup(server.Close)
	cert := filepath.Join(root, "test.pem")
	write(b, cert, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})))
	ci := rclonefs.GetConfig(context.Background())
	old := ci.CaCert
	ci.CaCert = []string{cert}
	b.Cleanup(func() { ci.CaCert = old })
	home := filepath.Join(root, "device")
	if c.s, err = New(filepath.Join(home, "accounts.conf"), home); err != nil {
		b.Fatal(err)
	}
	b.Cleanup(c.s.Close)
	accounts, err := engine.S3Profile("Lab", "us-east-1", "fixture", key, server.URL, true)
	if err != nil {
		b.Fatal(err)
	}
	if err = c.s.SetConfigPassword("", fixturePass); err != nil {
		b.Fatal(err)
	}
	if err = c.s.AddAccounts(accounts, ""); err != nil {
		b.Fatal(err)
	}
	return c
}

// first holds a request until the folder dir exists on the server. The
// returned function ends the hold once the request is served.
func (c *benchCloud) first(dir string) func() {
	if _, ok := c.made.Load(dir); ok {
		return func() {}
	}
	m, _ := c.making.LoadOrStore(dir, new(sync.Mutex))
	mu := m.(*sync.Mutex)
	mu.Lock()
	if _, ok := c.made.Load(dir); ok {
		mu.Unlock()
		return func() {}
	}
	return func() { c.made.Store(dir, true); mu.Unlock() }
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.code == 0 {
		w.code = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(p []byte) (int, error) {
	if w.code == 0 {
		w.code = http.StatusOK
	}
	return w.ResponseWriter.Write(p)
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// folder makes an empty local folder and a fresh cloud folder name.
func (c *benchCloud) folder(b *testing.B, direction string) Spec {
	c.next++
	name := fmt.Sprintf("%s%d", direction, c.next)
	x := Spec{Name: name, Local: filepath.Join(c.root, name), Cloud: "Lab", Remote: "vela-bucket/" + name, Direction: direction, Frequency: Manual}
	if err := os.Mkdir(x.Local, 0700); err != nil {
		b.Fatal(err)
	}
	return x
}

// measure reviews and runs a new task and checks that dst then holds the
// expected files.
func (c *benchCloud) measure(b *testing.B, x Spec, dst string, files int, size int64) {
	id := add(b, c.s, x, "")
	start := time.Now()
	run(b, c.s, id, "", "review")
	review := time.Since(start)
	for _, n := range []*atomic.Int64{&c.requests, &c.lists, &c.heads, &c.failed} {
		n.Store(0)
	}
	cpu, server := cpuTime(b), childTime(b, c.server)
	b.SetBytes(int64(files) * size)
	b.StartTimer()
	run(b, c.s, id, c.s.Plan(id).Digest, "ok")
	b.StopTimer()
	b.ReportMetric(review.Seconds(), "review-s")
	b.ReportMetric(float64(c.requests.Load()), "req/op")
	b.ReportMetric(float64(c.lists.Load()), "list/op")
	b.ReportMetric(float64(c.heads.Load()), "head/op")
	b.ReportMetric((cpuTime(b) - cpu).Seconds(), "cpu-s/op")
	b.ReportMetric((childTime(b, c.server) - server).Seconds(), "server-cpu-s/op")
	if n := c.failed.Load(); n > 0 {
		b.Fatalf("%d failed requests", n)
	}
	got, bytes := 0, int64(0)
	err := filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() == markerName {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		got++
		bytes += info.Size()
		return nil
	})
	if err != nil || got != files || bytes != int64(files)*size {
		b.Fatalf("%s holds %d files and %d bytes, want %d and %d: %v", dst, got, bytes, files, int64(files)*size, err)
	}
}

// rescan times a run of a synced task that finds nothing to change.
func (c *benchCloud) rescan(b *testing.B, id string) {
	for _, n := range []*atomic.Int64{&c.requests, &c.lists, &c.heads, &c.failed} {
		n.Store(0)
	}
	cpu := cpuTime(b)
	b.StartTimer()
	run(b, c.s, id, "", "ok")
	b.StopTimer()
	b.ReportMetric(float64(c.requests.Load()), "req/op")
	b.ReportMetric(float64(c.lists.Load()), "list/op")
	b.ReportMetric(float64(c.heads.Load()), "head/op")
	b.ReportMetric((cpuTime(b) - cpu).Seconds(), "cpu-s/op")
	if n := c.failed.Load(); n > 0 || len(c.s.Plan(id).Changes) != 0 {
		b.Fatalf("%d failed requests, %d changes", n, len(c.s.Plan(id).Changes))
	}
}

func cpuTime(b *testing.B) time.Duration {
	var u syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &u); err != nil {
		b.Fatal(err)
	}
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}

// childTime reads a running process's CPU time as ps reports it.
func childTime(b *testing.B, pid int) time.Duration {
	out, err := exec.Command("ps", "-o", "time=", "-p", fmt.Sprint(pid)).Output()
	if err != nil {
		b.Fatal(err)
	}
	var m, s float64
	if _, err = fmt.Sscanf(strings.TrimSpace(string(out)), "%f:%f", &m, &s); err != nil {
		b.Fatal(err)
	}
	return time.Duration((m*60 + s) * float64(time.Second))
}
