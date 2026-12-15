package engine

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io"
	"maps"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rclone/rclone/fs/fspath"
	"github.com/unknwon/goconfig"
	"golang.org/x/crypto/nacl/secretbox"
	"golang.org/x/text/unicode/norm"

	"vela/internal/l10n"
)

var (
	ErrLocked        = l10n.New("configWrong", "cannot unlock; check the password")
	ErrConfig        = l10n.New("readConfig", "cannot read connections; check the config file")
	ErrUnsupported   = l10n.New("configureFirst", "configure a supported rclone remote first")
	ErrDuplicate     = l10n.New("duplicateAccount", "a connection with this name exists")
	ErrShortPassword = l10n.New("passwordLength", "a new password needs at least 12 characters")
)

func ValidName(name string) bool { return fspath.CheckConfigName(name) == nil }

func randomID() string { var b [16]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }

type Cloud struct{ Name, Type string }
type Profiles map[string]map[string]string

const header = "RCLONE_ENCRYPT_V0:"

func key(pass string) [32]byte {
	return sha256.Sum256([]byte("[" + norm.NFKC.String(pass) + "][rclone-config]"))
}

// Decode rclone's documented V0 envelope locally. Never invoke password_command,
// read rclone environment settings, or change rclone's global encryption key.
func readConfig(file, pass string) ([]byte, error) {
	f, e := os.Open(file)
	if e != nil {
		return nil, ErrConfig
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 8<<20))
	if e != nil || len(b) >= 8<<20 {
		return nil, ErrConfig
	}
	for len(b) > 0 {
		line, rest, _ := bytes.Cut(b, []byte("\n"))
		line = bytes.TrimSpace(line)
		if len(line) == 0 || line[0] == '#' || line[0] == ';' {
			b = rest
			continue
		}
		if string(line) == header {
			data, err := base64.StdEncoding.DecodeString(string(bytes.TrimSpace(rest)))
			if err != nil || len(data) < 40 {
				return nil, ErrConfig
			}
			if pass == "" {
				return nil, ErrLocked
			}
			k := key(pass)
			var ok bool
			b, ok = secretbox.Open(nil, data[24:], (*[24]byte)(data[:24]), &k)
			if !ok {
				return nil, ErrLocked
			}
		}
		break
	}
	return b, nil
}

// ReadProfiles reads the rclone remotes of a config file.
func ReadProfiles(file, pass string, test bool) (Profiles, error) {
	v, err := readVault(file, pass, test)
	return v.profiles, err
}

// vault is the decrypted account store: rclone remotes, and in a section
// that is not a remote, the folder passwords Vela was asked to remember.
type vault struct {
	profiles Profiles
	keys     map[string]string
}

// keySection holds remembered folder passwords, obscured as rclone stores
// passwords. Its name is not a valid remote name, so it is never a connection.
const keySection = "vela:folder-keys"

func readVault(file, pass string, test bool) (vault, error) {
	b, err := readConfig(file, pass)
	if err != nil {
		return vault{}, err
	}
	cfg, e := goconfig.LoadFromReader(bytes.NewReader(b))
	if e != nil {
		return vault{}, ErrConfig
	}
	result := vault{profiles: Profiles{}, keys: map[string]string{}}
	for _, name := range cfg.GetSectionList() {
		if name == keySection {
			keys, err := cfg.GetSection(name)
			if err != nil {
				return vault{}, ErrConfig
			}
			result.keys = keys
			continue
		}
		if !ValidName(name) {
			continue
		}
		values, err := cfg.GetSection(name)
		if err != nil {
			return vault{}, ErrConfig
		}
		if !supported(values, test) {
			continue
		}
		result.profiles[name] = values
	}
	for name, values := range result.profiles {
		if values["type"] == "crypt" {
			base, p, ok := strings.Cut(values["remote"], ":")
			if !ok || result.profiles[base] == nil || result.profiles[base]["type"] == "crypt" || !safePrefix(p) {
				delete(result.profiles, name)
			}
		}
	}
	return result, nil
}

func safePrefix(p string) bool {
	return p == "" || !path.IsAbs(p) && p != "." && p != ".." && !strings.HasPrefix(p, "../") && path.Clean(p) == p && !strings.ContainsAny(p, ":\\\r\n\x00")
}

func supported(m map[string]string, test bool) bool {
	if m["type"] == "alias" {
		return test && filepath.IsAbs(m["remote"])
	}
	for k, v := range m {
		if v == "" {
			continue
		}
		if strings.Contains(k, "command") || strings.HasSuffix(k, "_file") || k == "env_auth" && v != "false" || k == "profile" || k == "role_arn" || k == "use_msi" && v != "false" || k == "service_account_credentials" || k == "client_credentials" && v != "false" {
			return false
		}
	}
	switch m["type"] {
	case "drive", "onedrive", "dropbox":
		for _, k := range []string{"auth_url", "token_url", "endpoint", "root_url", "upload_url", "client_credentials_endpoint"} {
			if m[k] != "" {
				return false
			}
		}
		return true
	case "crypt":
		return m["pass_bad_blocks"] != "true" && m["show_mapping"] != "true"
	case "s3":
		if m["endpoint"] != "" {
			u, e := url.Parse(m["endpoint"])
			if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
				return false
			}
		}
		return m["access_key_id"] != "" && m["secret_access_key"] != ""
	case "webdav":
		// A unix socket would carry the requests past the checked url.
		_, err := webdavURL(m["url"])
		return err == nil && webdavVendor(m["vendor"]) && m["unix_socket"] == ""
	}
	return false
}

func (p Profiles) hasName(name string) bool {
	for existing := range p {
		if strings.EqualFold(name, existing) {
			return true
		}
	}
	return false
}

func (p Profiles) Clouds() []Cloud {
	var out []Cloud
	for _, name := range slices.Sorted(maps.Keys(p)) {
		out = append(out, Cloud{name, p[name]["type"]})
	}
	return out
}

func (p Profiles) encode(pass string) ([]byte, error) { return encode(p, pass) }

// Write saves p as a new account store with no remembered folder passwords.
func (p Profiles) Write(file, pass string) error { return vault{profiles: p}.write(file, pass) }

func (v vault) write(file, pass string) error {
	sections := maps.Clone(v.profiles)
	if len(v.keys) > 0 {
		sections[keySection] = v.keys
	}
	encoded, e := encode(sections, pass)
	if e != nil {
		return e
	}
	return writeConfig(file, encoded)
}

func encode(sections map[string]map[string]string, pass string) ([]byte, error) {
	if strings.TrimSpace(pass) == "" {
		return nil, ErrLocked
	}
	cfg, e := goconfig.LoadFromReader(strings.NewReader(""))
	if e != nil {
		return nil, ErrConfig
	}
	for name, values := range sections {
		for k, v := range values {
			if strings.ContainsAny(k+v, "\r\n\x00") {
				return nil, ErrConfig
			}
			cfg.SetValue(name, k, v)
		}
	}
	var data bytes.Buffer
	if goconfig.SaveConfigData(cfg, &data) != nil {
		return nil, ErrConfig
	}
	return encryptConfig(data.Bytes(), pass), nil
}

func encryptConfig(data []byte, pass string) []byte {
	var nonce [24]byte
	rand.Read(nonce[:])
	k := key(pass)
	box := secretbox.Seal(nonce[:], data, &nonce, &k)
	return []byte(header + "\n" + base64.StdEncoding.EncodeToString(box) + "\n")
}

func writeConfig(file string, encoded []byte) error {
	f, e := os.CreateTemp(filepath.Dir(file), ".accounts-*")
	if e != nil {
		return ErrConfig
	}
	defer os.Remove(f.Name())
	_, e = f.Write(encoded)
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil || ce != nil || os.Rename(f.Name(), file) != nil {
		return ErrConfig
	}
	return nil
}
