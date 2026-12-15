package engine

import (
	"strconv"

	"github.com/rclone/rclone/fs/fspath"
)

// CryptFolder is used only for an explicit, encrypted export. Nothing is
// added to the account store or to the source rclone.conf.
type CryptFolder struct {
	Name, Cloud, Remote, Mode, Password string
}

// Export returns a standalone rclone configuration under the existing vault
// password, including the latest tokens and the dependencies of crypt remotes.
func (a *Accounts) Export(folders []CryptFolder) ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pass == "" {
		return nil, ErrLocked
	}
	v, err := a.read()
	if err != nil {
		return nil, err
	}
	profiles := v.profiles
	if len(profiles) == 0 {
		return nil, ErrConfig
	}
	for _, folder := range folders {
		base := profiles[folder.Cloud]
		if base == nil || base["type"] == "crypt" || !safePrefix(folder.Remote) || folder.Remote == "" {
			return nil, ErrConfig
		}
		opts, err := cryptOptions(folder.Password, folder.Mode)
		if err != nil {
			return nil, err
		}
		opts["type"] = "crypt"
		opts["remote"] = folder.Cloud + ":" + folder.Remote
		prefix := "Vela-" + fspath.MakeConfigName(folder.Name)
		name := prefix
		for n := 2; profiles.hasName(name); n++ {
			name = prefix + "-" + strconv.Itoa(n)
		}
		profiles[name] = opts
	}
	return profiles.encode(a.pass)
}
