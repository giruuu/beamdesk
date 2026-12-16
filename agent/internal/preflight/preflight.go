// Package preflight discovers local dependencies and network settings for setup.
package preflight

import (
	"errors"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
)

type Status struct {
	OS              string `json:"os"`
	FFmpegFound     bool   `json:"ffmpegFound"`
	FFmpegPath      string `json:"ffmpegPath"`
	InstallHint     string `json:"installHint"`
	ScreenRecording string `json:"screenRecording"`
	Accessibility   string `json:"accessibility"`
}

func Check() Status {
	path := FindFFmpeg()
	screen, access := permissions()
	return Status{runtime.GOOS, path != "", path, InstallHint, screen, access}
}

func FindFFmpeg() string {
	exe, _ := os.Executable()
	return findFFmpeg(os.Getenv("BEAMDESK_FFMPEG"), exe, platformPaths())
}

// ResolveFFmpeg accepts an explicit executable or a PATH command. Ignore
// relative search results, even if the process permits current-directory lookup.
func ResolveFFmpeg(candidate string) string {
	path, err := exec.LookPath(candidate)
	if err != nil || !filepath.IsAbs(path) {
		return ""
	}
	if runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(path), ".exe") {
		return ""
	}
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return path
}

func findFFmpeg(override, executable string, extra []string) string {
	candidates := []string{override}
	if executable != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(executable), "ffmpeg"))
	}
	candidates = append(candidates, "ffmpeg")
	for _, candidate := range append(candidates, extra...) {
		if candidate == "" {
			continue
		}
		if path := ResolveFFmpeg(candidate); path != "" {
			return path
		}
	}
	return ""
}

type Candidate struct {
	IP        string `json:"ip"`
	Iface     string `json:"iface"`
	Preferred bool   `json:"preferred"`
}

func DiscoverLANIPs() []Candidate {
	candidates := []Candidate{}
	interfaces, _ := net.Interfaces()
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, addr := range addrs {
			prefix, err := netip.ParsePrefix(addr.String())
			ip := prefix.Addr()
			if err != nil || !ip.Is4() || (!ip.IsGlobalUnicast() && !ip.IsLinkLocalUnicast()) {
				continue
			}
			candidates = append(candidates, Candidate{IP: ip.String(), Iface: iface.Name})
		}
	}
	rank(candidates)
	return candidates
}

var sharedRange = netip.MustParsePrefix("100.64.0.0/10")

func score(c Candidate) int {
	ip, _ := netip.ParseAddr(c.IP)
	name := strings.ToLower(c.Iface)
	if ip.IsLinkLocalUnicast() {
		return -2
	}
	if sharedRange.Contains(ip) {
		return -1
	}
	for _, prefix := range []string{"docker", "veth", "br-", "utun", "awdl", "llw", "virtualbox", "vmware", "tailscale", "tun", "tap", "wg", "bridge", "vbox", "vmnet"} {
		if strings.HasPrefix(name, prefix) {
			return -1
		}
	}
	n := 0
	if ip.IsPrivate() {
		n += 2
	}
	for _, prefix := range []string{"en", "eth", "wlan", "wi-fi", "wl"} {
		if strings.HasPrefix(name, prefix) {
			n++
			break
		}
	}
	return n
}

func rank(ips []Candidate) {
	sort.SliceStable(ips, func(i, j int) bool { return score(ips[i]) > score(ips[j]) })
	for i := range ips {
		ips[i].Preferred = i == 0
	}
}

// Listen keeps the successful socket open so another process cannot claim it
// between choosing the port and starting the HTTP server.
func Listen(port int, pinned bool) (net.Listener, error) {
	for offset := 0; ; offset++ {
		l, err := net.Listen("tcp", ":"+strconv.Itoa(port+offset))
		// Windows reports WSAEADDRINUSE instead of the Unix errno.
		busy := errors.Is(err, syscall.EADDRINUSE) || (runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(10048)))
		if !busy || pinned || offset == 10 || port+offset >= 65535 {
			return l, err
		}
	}
}
