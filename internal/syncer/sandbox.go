package syncer

import (
	"os"
	"path/filepath"
	"strings"
)

// NewLocalTest creates a fresh test workspace with no production tasks or credentials.
func NewLocalTest() (*Service, string, error) {
	dir, err := os.MkdirTemp("", "Vela-Test-")
	if err != nil {
		return nil, "", err
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil || strings.ContainsAny(root, "\r\n") {
		return nil, "", errCreateTest
	}
	for _, name := range []string{"Local", "Cloud", "Restore"} {
		if err = os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			return nil, "", err
		}
	}
	if err = os.WriteFile(filepath.Join(root, "Local", "Hello.txt"), []byte("Vela local two-way sync test\n"), 0600); err != nil {
		return nil, "", err
	}
	config := filepath.Join(root, ".rclone.conf")
	alias := "[TestCloud]\ntype = alias\nremote = " + filepath.Join(root, "Cloud") + "\n"
	if err = os.WriteFile(config, []byte(alias), 0600); err != nil {
		return nil, "", err
	}
	service, err := New(config, filepath.Join(root, ".state"))
	if err != nil {
		return nil, "", err
	}
	service.c.Test = true
	service.testRoot = root
	return service, root, nil
}
