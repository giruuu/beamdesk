package config

import (
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestReadSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "BeamDesk", "config.json")
	c, err := Read(path)
	if err != nil || c.Port != 8443 || c.FPS != 60 || c.TLS || !c.AutoOpenBrowser || c.FirstRunCompleted || c.STUNURL != "stun:stun.l.google.com:19302" {
		t.Fatalf("defaults %+v, %v", c, err)
	}
	c.FirstRunCompleted = true
	c.RelaySecret = "test secret"
	for _, fps := range []int{30, 90} {
		c.FPS = fps
		if err := c.Save(path); err != nil {
			t.Fatal(err)
		}
		got, err := Read(path)
		if err != nil || got != c {
			t.Fatal("config round trip failed", err)
		}
	}
	if runtime.GOOS != "windows" {
		for name, perm := range map[string]os.FileMode{path: 0600, filepath.Dir(path): 0700} {
			info, err := os.Stat(name)
			if err != nil || info.Mode().Perm() != perm {
				t.Fatal("wrong permissions", name, info, err)
			}
		}
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatal("temporary file left behind")
	}
}

func TestPrecedence(t *testing.T) {
	c := Defaults()
	c.Port = 9999
	c.FirstRunCompleted = true
	for key, value := range map[string]string{
		"PORT": "invalid", "FPS": "45", "TLS": "true", "SHARE_DIR": "share", "PREFERRED_IP": "10.1.2.3", "AUTO_OPEN": "false",
		"RELAY": "https://relay.example", "RELAY_SECRET": "a", "STUN": "b", "TURN": "c", "TURN_USER": "d", "TURN_PASS": "e",
	} {
		t.Setenv("BEAMDESK_"+key, value)
	}
	f := flag.NewFlagSet("test", flag.ContinueOnError)
	flags := Defaults()
	flags.BindFlags(f)
	if err := f.Parse([]string{"--port", "8443", "--tls=false"}); err != nil {
		t.Fatal(err)
	}
	pinned, err := c.ApplyOverrides(f)
	if err != nil || !pinned || c.Port != 8443 || c.TLS || c.AutoOpenBrowser || c.FPS != 45 || !c.FirstRunCompleted ||
		c.ShareDir != "share" || c.PreferredIP != "10.1.2.3" || c.RelayURL != "https://relay.example" || c.RelaySecret != "a" ||
		c.STUNURL != "b" || c.TURNURL != "c" || c.TURNUser != "d" || c.TURNPass != "e" {
		t.Fatal("unexpected settings", c, err)
	}
	if _, err = c.ApplyOverrides(flag.NewFlagSet("empty", flag.ContinueOnError)); err == nil {
		t.Fatal("accepted invalid environment variable")
	}
}

func TestShareDir(t *testing.T) {
	c := Defaults()
	for _, dir := range []string{"", " ", "/", "/etc", "/usr/bin", "/System", "/bin", `C:\`, `C:\Windows`, `C:\Windows\System32`} {
		c.ShareDir = dir
		if err := c.Validate(); err == nil {
			t.Errorf("accepted %q", dir)
		}
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(t.TempDir(), "system")
		if err := os.Symlink("/etc", link); err != nil {
			t.Fatal(err)
		}
		c.ShareDir = filepath.Join(link, "new-folder")
		if c.Validate() == nil {
			t.Fatal("accepted symlink into system directory")
		}
	}
}

func TestShareHomeAndLinks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	c := Defaults()
	for _, dir := range []string{home, "~", "C:relative", `\\server\share`, `\\?\C:\Windows`} {
		c.ShareDir = dir
		if c.Validate() == nil {
			t.Errorf("accepted %q", dir)
		}
	}
	c.ShareDir = "~/Downloads/BeamDesk"
	if err := c.Validate(); err != nil || c.ShareDir != filepath.Join(home, "Downloads", "BeamDesk") {
		t.Fatalf("default share: %q, %v", c.ShareDir, err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	for _, target := range []string{home, filepath.Join(home, "missing"), "/etc"} {
		link := filepath.Join(t.TempDir(), "alias")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		c.ShareDir = link
		if target != home {
			c.ShareDir = filepath.Join(link, "new", "folder")
		}
		if c.Validate() == nil {
			t.Errorf("accepted alias to %q", target)
		}
	}
}

func TestConfigPathSafety(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix directory permissions and symlinks")
	}
	c := Defaults()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("config update did not restore 0600", err)
	}
	for _, target := range []string{dir, path} {
		link := filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		if target == dir {
			link = filepath.Join(link, "config.json")
		}
		if _, err := Read(link); err == nil || c.Save(link) == nil {
			t.Fatal("accepted linked config location")
		}
	}
	if err := os.Chmod(dir, 0777); err != nil {
		t.Fatal(err)
	}
	if c.Save(path) == nil {
		t.Fatal("accepted writable configuration directory")
	}
}

func TestSecretFlagDefaults(t *testing.T) {
	c := Defaults()
	c.RelaySecret, c.TURNPass = "private", "private"
	flags := flag.NewFlagSet("test", flag.ContinueOnError)
	c.BindFlags(flags)
	for _, name := range []string{"relay-secret", "turn-pass"} {
		if flags.Lookup(name).DefValue != "" {
			t.Errorf("secret exposed in help for %s", name)
		}
	}
}

func TestEmptyShareDirEnvIgnored(t *testing.T) {
	t.Setenv("BEAMDESK_SHARE_DIR", "")
	c := Defaults()
	want := c.ShareDir
	if _, err := c.ApplyOverrides(flag.NewFlagSet("empty", flag.ContinueOnError)); err != nil {
		t.Fatalf("ApplyOverrides returned error: %v", err)
	}
	if c.ShareDir != want {
		t.Fatalf("empty BEAMDESK_SHARE_DIR overwrote default: got %q, want %q", c.ShareDir, want)
	}
}
