package preflight

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestFFmpegOrder(t *testing.T) {
	paths := []string{}
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	for i := 0; i < 4; i++ {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, nil, 0700); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	t.Setenv("PATH", filepath.Dir(paths[2]))
	t.Setenv("BEAMDESK_FFMPEG", paths[0])
	if got := FindFFmpeg(); got != paths[0] {
		t.Fatal("missing override", got)
	}
	for _, path := range paths {
		if got := findFFmpeg(paths[0], filepath.Join(filepath.Dir(paths[1]), "app"), paths[3:]); got != path {
			t.Fatalf("got %s, want %s", got, path)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	if findFFmpeg("", "", nil) != "" {
		t.Fatal("reported missing ffmpeg as installed")
	}
}

func TestRank(t *testing.T) {
	for _, name := range []string{"en0", "en1", "eth0", "wlan0", "Wi-Fi", "Ethernet"} {
		ips := []Candidate{{IP: "169.254.0.1", Iface: "en1"}, {IP: "100.80.0.1", Iface: "en0"}}
		for _, virtual := range []string{"utun0", "docker0", "veth0", "br-1", "awdl0", "llw0", "vEthernet", "VirtualBox", "VMware"} {
			ips = append(ips, Candidate{IP: "10.0.0.1", Iface: virtual})
		}
		ips = append(ips, Candidate{IP: "192.168.2.1", Iface: name})
		rank(ips)
		if ips[0].Iface != name || !ips[0].Preferred {
			t.Fatal(ips)
		}
		for _, c := range ips[1:] {
			if c.Preferred {
				t.Fatal("multiple preferred candidates")
			}
		}
	}
}

func TestPortFallback(t *testing.T) {
	busy, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	port := busy.Addr().(*net.TCPAddr).Port
	if port > 65525 {
		t.Skip("not enough higher ports")
	}
	if l, err := Listen(port, true); err == nil {
		l.Close()
		t.Fatal("accepted busy pinned port")
	}
	l, err := Listen(port, false)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if p := l.Addr().(*net.TCPAddr).Port; p <= port || p > port+10 {
		t.Fatal("unexpected fallback", p)
	}
}

func TestResolveFFmpeg(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, nil, 0700); err != nil {
		t.Fatal(err)
	}
	if got := ResolveFFmpeg(path); got != path {
		t.Fatal("executable not resolved", got)
	}
	for _, candidate := range []string{dir, "./" + name, path + " -version", path + ";echo"} {
		if got := ResolveFFmpeg(candidate); got != "" {
			t.Fatalf("accepted %q as %q", candidate, got)
		}
	}
	if runtime.GOOS == "windows" {
		path := filepath.Join(dir, "ffmpeg.bat")
		if err := os.WriteFile(path, nil, 0700); err != nil {
			t.Fatal(err)
		}
		if ResolveFFmpeg(path) != "" {
			t.Fatal("accepted a batch file")
		}
	} else {
		if err := os.Chmod(path, 0600); err != nil {
			t.Fatal(err)
		}
		if ResolveFFmpeg(path) != "" {
			t.Fatal("accepted a non-executable file")
		}
	}
}
