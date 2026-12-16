//go:build darwin && cgo

package preflight

/*
#cgo LDFLAGS: -framework CoreGraphics -framework ApplicationServices -framework CoreFoundation
#include <ApplicationServices/ApplicationServices.h>
#include <CoreGraphics/CoreGraphics.h>

static void requestAccessibility(void) {
 const void *keys[] = { kAXTrustedCheckOptionPrompt };
 const void *values[] = { kCFBooleanTrue };
 CFDictionaryRef opts = CFDictionaryCreate(NULL, keys, values, 1,
     &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
 AXIsProcessTrustedWithOptions(opts);
 CFRelease(opts);
}
*/
import "C"

const InstallHint = "Install FFmpeg with Homebrew: brew install ffmpeg"

func platformPaths() []string { return []string{"/opt/homebrew/bin/ffmpeg", "/usr/local/bin/ffmpeg"} }

func permissions() (string, string) {
	screen, access := "missing", "missing"
	if bool(C.CGPreflightScreenCaptureAccess()) {
		screen = "granted"
	}
	if C.AXIsProcessTrusted() != 0 {
		access = "granted"
	}
	return screen, access
}

func Request(target string) {
	switch target {
	case "accessibility":
		C.requestAccessibility()
	case "screen_recording":
		C.CGRequestScreenCaptureAccess()
	}
}
