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
