// Package config loads BeamDesk settings and persists user changes.
package config

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Settings is the public portion of the configuration.
type Settings struct {
	Port              int    `json:"port"`
	FPS               int    `json:"fps"`
	TLS               bool   `json:"tls"`
	ShareDir          string `json:"shareDir"`
	PreferredIP       string `json:"preferredIP"`
	AutoOpenBrowser   bool   `json:"autoOpenBrowser"`
	FirstRunCompleted bool   `json:"firstRunCompleted"`
	RelayURL          string `json:"relayURL"`
	STUNURL           string `json:"stunURL"`
	TURNURL           string `json:"turnURL"`
	TURNUser          string `json:"turnUser"`
}

type Config struct {
	Settings
	RelaySecret string `json:"relaySecret,omitempty"`
	TURNPass    string `json:"turnPass,omitempty"`
}

func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "BeamDesk", "config.json"), nil
}

func Defaults() Config {
	home, err := os.UserHomeDir()
	share := filepath.Join(home, "Downloads", "BeamDesk")
	if err != nil {
		share = "./BeamDeskFiles"
	}
	return Config{Settings: Settings{Port: 8443, FPS: 60, ShareDir: share, AutoOpenBrowser: true, STUNURL: "stun:stun.l.google.com:19302"}}
}

func Read(path string) (Config, error) {
	c := Defaults()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	err = json.Unmarshal(data, &c)
	return c, err
}

func (c *Config) BindFlags(f *flag.FlagSet) {
	f.IntVar(&c.Port, "port", c.Port, "Listen port")
	f.IntVar(&c.FPS, "fps", c.FPS, "Video capture frame rate")
	f.BoolVar(&c.TLS, "tls", c.TLS, "Serve HTTPS with a self-signed certificate")
	f.StringVar(&c.ShareDir, "share-dir", c.ShareDir, "Directory for file uploads and downloads")
	f.StringVar(&c.PreferredIP, "preferred-ip", c.PreferredIP, "Preferred LAN address")
	f.BoolVar(&c.AutoOpenBrowser, "auto-open", c.AutoOpenBrowser, "Open the setup page on startup")
	f.StringVar(&c.RelayURL, "relay", c.RelayURL, "Internet signaling relay URL")
	f.StringVar(&c.RelaySecret, "relay-secret", c.RelaySecret, "Relay secret")
	f.StringVar(&c.STUNURL, "stun", c.STUNURL, "STUN server URL")
	f.StringVar(&c.TURNURL, "turn", c.TURNURL, "TURN server URL")
	f.StringVar(&c.TURNUser, "turn-user", c.TURNUser, "TURN username")
	f.StringVar(&c.TURNPass, "turn-pass", c.TURNPass, "TURN password")
}

// ApplyOverrides reuses the flag parsers for the corresponding environment variables.
// Visit distinguishes explicit flags (including false and zero) from defaults.
func (c *Config) ApplyOverrides(cli *flag.FlagSet) (portPinned bool, err error) {
	values := flag.NewFlagSet("settings", flag.ContinueOnError)
	c.BindFlags(values)
	explicit := map[string]string{}
	cli.Visit(func(f *flag.Flag) { explicit[f.Name] = f.Value.String() })
	values.VisitAll(func(f *flag.Flag) {
		if err != nil {
			return
		}
		key := "BEAMDESK_" + strings.ToUpper(strings.ReplaceAll(f.Name, "-", "_"))
		value, ok := explicit[f.Name]
		if !ok {
			value, ok = os.LookupEnv(key)
		}
		if ok && f.Value.Set(value) != nil {
			err = fmt.Errorf("invalid %s value", key)
		}
	})
	_, portPinned = explicit["port"]
	return
}

func (c *Config) Validate() error {
	if c.Port < 1024 || c.Port > 65535 {
		return errors.New("port must be between 1024 and 65535")
	}
	if c.FPS < 1 || c.FPS > 120 {
		return errors.New("fps must be between 1 and 120")
	}
	if c.RelayURL != "" {
		u, err := url.Parse(c.RelayURL)
		if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "ws" && u.Scheme != "wss" && u.Scheme != "http" && u.Scheme != "https") {
			return errors.New("enter an HTTP or WebSocket relay base URL without credentials, query or fragment")
		}
	}
	if len(c.ShareDir) >= 2 && c.ShareDir[1] == ':' && filepath.VolumeName(c.ShareDir) == "" {
		return errors.New("invalid drive path")
	}
	if strings.TrimSpace(c.ShareDir) == "" {
		return errors.New("shareDir cannot be empty")
	}
	dir, err := filepath.Abs(c.ShareDir)
	if err != nil {
		return err
	}
	// Resolve existing ancestors before creating anything, including through symlinks.
	ancestor := dir
	for {
		resolved, err := filepath.EvalSymlinks(ancestor)
		if err == nil {
			rest, _ := filepath.Rel(ancestor, dir)
			if protectedDir(filepath.Join(resolved, rest)) {
				return errors.New("choose a shared folder outside system directories")
			}
			break
		}
		if !errors.Is(err, os.ErrNotExist) || filepath.Dir(ancestor) == ancestor {
			return err
		}
		ancestor = filepath.Dir(ancestor)
	}
	c.ShareDir = dir
	return nil
}

func protectedDir(dir string) bool {
	path := strings.ToLower(filepath.ToSlash(strings.TrimPrefix(dir, filepath.VolumeName(dir))))
	switch path {
	case "", "/", "/var", "/private", "/private/var", "/users", "/home", "/library", "/applications", "/opt", "/tmp", "/private/tmp":
		return true
	}
	for _, prefix := range []string{"/etc", "/private/etc", "/system", "/usr", "/bin", "/sbin", "/dev", "/proc", "/sys", "/boot", "/lib", "/lib64", "/windows", "/program files", "/program files (x86)", "/programdata"} {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

func (c Config) Save(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".config-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	encoder := json.NewEncoder(f)
	encoder.SetIndent("", "  ")
	err = encoder.Encode(c)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
