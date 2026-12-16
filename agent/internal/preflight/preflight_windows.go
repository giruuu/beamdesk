package preflight

import (
	"os"
	"path/filepath"
)

const InstallHint = "Install FFmpeg with WinGet: winget install Gyan.FFmpeg"

func platformPaths() []string {
	return []string{
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "WinGet", "Links", "ffmpeg.exe"),
		`C:\ffmpeg\bin\ffmpeg.exe`,
		filepath.Join(os.Getenv("USERPROFILE"), "scoop", "shims", "ffmpeg.exe"),
		`C:\ProgramData\chocolatey\bin\ffmpeg.exe`,
	}
}

func permissions() (string, string) { return "not_applicable", "not_applicable" }
func Request(string)                {}
