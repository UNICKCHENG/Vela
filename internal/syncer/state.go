// Package syncer plans, schedules and verifies folder synchronization.
package syncer

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"vela/internal/engine"
	"vela/internal/l10n"
)

type Status struct {
	KeyRef string `json:",omitempty"`
	Spec
	ID, State            string
	Message              l10n.Message
	Done, Total, Updated int64
	Locked               bool
	Skipped              *Skips `json:",omitempty"`
}

// Skips lists, sorted, the paths the last plan left alone because they
// cannot be synced safely. It is immutable once exposed through Status,
// which stays comparable.
type Skips struct{ Paths []string }

type Event struct {
	At      int64
	Name    string
	Message l10n.Message
}

type Task struct {
	History []Event
	Status
	Marker  marker
	LocalID string
	Base    *Snapshot
	// Attempted is when the last run ended, in Unix seconds. Failures
	// counts the runs since then that ended in an error, back to the last
	// one that did not. Together they set when an error is retried.
	Attempted int64 `json:",omitempty"`
	Failures  int   `json:",omitempty"`
}

type Service struct {
	keys       FolderKeys
	sources    []string
	testRoot   string
	mu         sync.Mutex
	c          client
	home       string
	lock       *os.File
	tasks      map[string]*Task
	secrets    map[string]string
	pending    map[string]Plan
	cancel     map[string]context.CancelFunc
	quit       chan struct{}
	jobs       sync.WaitGroup
	notify     func()
	reschedule chan struct{}
	writer     chan struct{}
	// label names conflict copies, as "report (conflict 2026-12-01 093000).txt".
	label string
}

func randomID() string {
	var buf [16]byte
	rand.Read(buf[:])
	return hex.EncodeToString(buf[:])
}

func New(config, home string) (*Service, error) {
	s := &Service{home: home, c: client{&engine.Accounts{File: config}}, writer: make(chan struct{}, 1), tasks: map[string]*Task{}, secrets: map[string]string{}, pending: map[string]Plan{}, cancel: map[string]context.CancelFunc{}, quit: make(chan struct{}), label: "conflict"}
	if err := os.MkdirAll(home, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(home)
	if err != nil || !info.IsDir() || !privateDir(home, info) {
		return nil, errPrivateState
	}
	f, err := os.OpenFile(filepath.Join(home, "lock"), os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	if lockState(f) != nil {
		f.Close()
		return nil, errRunning
	}
	s.lock = f
	if data, err := os.ReadFile(filepath.Join(home, "sources")); !os.IsNotExist(err) {
		if err != nil || json.Unmarshal(data, &s.sources) != nil {
			f.Close()
			return nil, errCorrupt
		}
	}
	files, err := os.ReadDir(home)
	if err != nil {
		f.Close()
		return nil, err
	}
	for _, item := range files {
		if filepath.Ext(item.Name()) != ".json" {
			continue
		}
		var t Task
		b, err := os.ReadFile(filepath.Join(home, item.Name()))
		// ue-perf-lint:ignore Each private task file contains one independent state record read at startup.
		if err == nil {
			err = json.Unmarshal(b, &t)
		}
		t.upgrade()
		if err != nil || t.ID+".json" != item.Name() || len(t.ID) != 32 || validate(t.Spec) != nil {
			f.Close()
			return nil, errCorrupt
		}
		if s.checkRoots(t.Spec, "") != nil {
			f.Close()
			return nil, errSavedOverlap
		}
		t.Base.dropStamps()
		if s.interrupted(t.ID) || t.State == "run" || t.State == "review" {
			t.State = "pause"
			t.Message = interrupted
		}
		t.Locked = t.Crypt != ""
		s.tasks[t.ID] = &t
	}
	return s, nil
}

// dropStamps converts local times saved before 2026-12 as "mtime/stamp",
// where the stamp held inode and ctime, to plain mtime. It is a no-op on
// current data, so loading twice gives the same baseline.
func (n *Snapshot) dropStamps() {
	if n == nil {
		return
	}
	for k, f := range n.Local {
		f.ModTime, _, _ = strings.Cut(f.ModTime, "/")
		n.Local[k] = f
	}
}

// SetConflictLabel sets the word that names conflict copies, in the
// language the app is shown in. A label that cannot be part of a file name
// is ignored.
func (s *Service) SetConflictLabel(label string) {
	if label == "" || strings.Contains(label, "/") || !validPath(label) {
		return
	}
	s.mu.Lock()
	s.label = label
	s.mu.Unlock()
}

func (s *Service) conflictLabel() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.label
}

func (s *Service) Close() {
	s.mu.Lock()
	s.notify = nil
	close(s.quit)
	for _, stop := range s.cancel {
		stop()
	}
	s.mu.Unlock()
	s.jobs.Wait()
	clear(s.secrets)
	s.c.Clear()
	s.lock.Close()
}

func (s *Service) persist(t *Task) error {
	return s.saveState(t.ID+".json", t)
}

func (s *Service) saveState(name string, value any) error {
	f, err := os.CreateTemp(s.home, ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(value)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(s.home, name))
}

// OnChange registers the UI wakeup for background work. It runs outside
// the service lock and must post to the window thread.
func (s *Service) OnChange(fn func()) {
	s.mu.Lock()
	s.notify = fn
	s.mu.Unlock()
}

func (s *Service) changed() {
	s.mu.Lock()
	notify := s.notify
	s.mu.Unlock()
	if notify != nil {
		notify()
	}
}

func (s *Service) Statuses() []Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Status
	for _, t := range s.tasks {
		out = append(out, t.Status)
	}
	return out
}

func (s *Service) History() []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	var items []Event
	for _, t := range s.tasks {
		items = append(items, t.History...)
	}
	return items
}
