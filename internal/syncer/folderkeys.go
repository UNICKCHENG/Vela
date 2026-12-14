package syncer

// FolderKeys is the system credential store. A random reference, never the
// password itself, is included in the task record.
type FolderKeys interface {
	Get(string) ([]byte, error)
	Set(string, []byte) error
	Delete(string) error
}

// UseFolderKeys is called once before the service is exposed to the UI.
func (s *Service) UseFolderKeys(keys FolderKeys) { s.keys = keys }

// Never hold the service mutex across a Keychain prompt.
func (s *Service) restoreKeys(active map[string]bool) {
	if s.keys == nil {
		return
	}
	for _, v := range s.Statuses() {
		if !v.Remember || !v.Locked || !active[v.Cloud] || v.KeyRef == "" {
			continue
		}
		key, err := s.keys.Get(v.KeyRef)
		if err != nil || len(key) == 0 {
			continue
		}
		s.mu.Lock()
		t := s.tasks[v.ID]
		if t != nil && t.Remember && t.Locked && t.KeyRef == v.KeyRef && s.cancel[t.ID] == nil {
			s.secrets[t.ID] = string(key)
			t.Locked = false
			s.wakeScheduler()
		}
		s.mu.Unlock()
		clear(key)
	}
}

// Unlock starts the same checked sync as Start. Remember only after the
// password has passed cloud verification, never on a failed attempt.
func (s *Service) Unlock(id, password string, remember bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.tasks[id]
	if t == nil || !t.Locked || s.cancel[id] != nil {
		return busy
	}
	previous := t.Remember
	t.Remember = remember
	if err := s.startLocked(id, password, ""); err != nil {
		t.Remember = previous
		return err
	}
	return nil
}

// Called after successful verification, outside the writer slot and mutex.
func (s *Service) saveFolderKey(t *Task, secret string, renew bool) bool {
	if !t.Remember || t.Crypt == "" {
		t.KeyRef = ""
		return true
	}
	if !renew && t.KeyRef != "" {
		return true
	}
	ref := randomID()
	if s.keys == nil || s.keys.Set(ref, []byte(secret)) != nil {
		t.Remember = false
		t.KeyRef = ""
		return false
	}
	t.KeyRef = ref
	return true
}

// Release a retired reference only after its replacement is durable.
func (s *Service) dropKeyLocked(ref string) {
	if ref == "" || s.keys == nil {
		return
	}
	s.jobs.Add(1)
	go func() { defer s.jobs.Done(); _ = s.keys.Delete(ref) }()
}
