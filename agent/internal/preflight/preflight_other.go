//go:build !windows && (!darwin || !cgo)

package preflight

import "runtime"

const InstallHint = "Install FFmpeg with your system package manager and add it to PATH."

func platformPaths() []string { return nil }
func permissions() (string, string) {
	if runtime.GOOS == "darwin" {
		return "missing", "missing"
	}
	return "not_applicable", "not_applicable"
}
func Request(string) {}
