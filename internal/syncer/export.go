package syncer

import (
	"maps"
	"os"
	"path/filepath"
	"slices"

	"vela/internal/engine"
)

// Take a snapshot before showing the save dialog. A locked or unverified
// folder must never silently disappear from a requested key export.
func (s *Service) ExportConfig(includeKeys bool) ([]byte, error) {
	var folders []engine.CryptFolder
	if includeKeys {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, id := range slices.Sorted(maps.Keys(s.tasks)) {
			t := s.tasks[id]
			if t.Crypt == "" {
				continue
			}
			if t.Locked || t.State == "run" || t.Marker.ID == "" || t.Base == nil || s.secrets[id] == "" {
				return nil, ErrExportLocked
			}
			folders = append(folders, engine.CryptFolder{Name: t.Name, Cloud: t.Cloud, Remote: t.Remote, Mode: t.Crypt, Password: s.secrets[id]})
		}
	}
	return s.c.Export(folders)
}

// Create a new private file. Never replace a user's existing rclone.conf.
func (s *Service) SaveExport(file string, data []byte) error {
	if !filepath.IsAbs(file) {
		return ErrExportPath
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(file))
	if err != nil {
		return ErrExportPath
	}
	file = filepath.Join(dir, filepath.Base(file))
	if overlap(file, s.home) {
		return ErrExportPath
	}
	if _, err := os.Lstat(file); !os.IsNotExist(err) {
		return ErrExportPath
	}
	s.mu.Lock()
	err = s.protectConfig(file)
	s.mu.Unlock()
	if err != nil {
		return ErrExportPath
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if os.IsExist(err) {
		return ErrExportPath
	}
	if err != nil {
		return ErrExportWrite
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil {
		os.Remove(file)
		return ErrExportWrite
	}
	return nil
}
