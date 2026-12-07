//go:build darwin

package input

/*
#cgo LDFLAGS: -framework CoreGraphics -framework CoreFoundation -framework ApplicationServices
#include <CoreGraphics/CoreGraphics.h>
#include <ApplicationServices/ApplicationServices.h>
#include <stdbool.h>

static bool isAccessibilityTrusted() {
	return AXIsProcessTrusted();
}

static void postMouseEvent(CGEventType type, double x, double y, CGMouseButton button) {
	CGEventRef ev = CGEventCreateMouseEvent(NULL, type, CGPointMake(x, y), button);
	if (ev != NULL) {
		CGEventPost(kCGHIDEventTap, ev);
		CFRelease(ev);
	}
}

static void postScrollEvent(int32_t deltaY) {
	CGEventRef ev = CGEventCreateScrollWheelEvent(NULL, kCGScrollEventUnitPixel, 1, deltaY);
	if (ev != NULL) {
		CGEventPost(kCGHIDEventTap, ev);
		CFRelease(ev);
	}
}

static void postKeyEvent(CGKeyCode keyCode, int down, CGEventFlags flags) {
	CGEventRef ev = CGEventCreateKeyboardEvent(NULL, keyCode, down != 0);
	if (ev != NULL) {
		if (flags != 0) {
			CGEventSetFlags(ev, flags);
		}
		CGEventPost(kCGHIDEventTap, ev);
		CFRelease(ev);
	}
}
*/
import "C"

import (
	"fmt"
	"log"
	"strings"
	"sync"
)

type darwinInjector struct {
	mu          sync.Mutex
	curX        int
	curY        int
	initialized bool
	leftDown    bool
}

// NewInjector returns a macOS CoreGraphics-backed input injector.
func NewInjector() Injector {
	if !bool(C.isAccessibilityTrusted()) {
		log.Println("WARNING: macOS Accessibility permission is NOT granted to this app/terminal.")
		log.Println("WARNING: Mouse & keyboard control will NOT work until you enable it in:")
		log.Println("WARNING: System Settings -> Privacy & Security -> Accessibility")
	}
	return &darwinInjector{}
}

func (d *darwinInjector) displaySize() (int, int) {
	id := C.CGMainDisplayID()
	w := int(C.CGDisplayPixelsWide(id))
	h := int(C.CGDisplayPixelsHigh(id))
	return w, h
}

func (d *darwinInjector) ensureCursor(w, h int) {
	if !d.initialized {
		d.curX = w / 2
		d.curY = h / 2
		d.initialized = true
	}
}

func darwinButtonTypes(button string) (C.CGEventType, C.CGEventType, C.CGMouseButton, error) {
	switch button {
	case "", "left":
		return C.kCGEventLeftMouseDown, C.kCGEventLeftMouseUp, C.kCGMouseButtonLeft, nil
	case "right":
		return C.kCGEventRightMouseDown, C.kCGEventRightMouseUp, C.kCGMouseButtonRight, nil
	case "middle":
		return C.kCGEventOtherMouseDown, C.kCGEventOtherMouseUp, C.kCGMouseButtonCenter, nil
	default:
		return 0, 0, 0, fmt.Errorf("unsupported mouse button: %q", button)
	}
}

func (d *darwinInjector) Inject(ev Event) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	w, h := d.displaySize()
	d.ensureCursor(w, h)

	resolvePos := func() (int, int) {
		if ev.UseCursor {
			return d.curX, d.curY
		}
		px, py := ScaleCoords(ev.X, ev.Y, w, h)
		d.curX, d.curY = px, py
		return px, py
	}

	switch ev.Type {
	case "move":
		px, py := ScaleCoords(ev.X, ev.Y, w, h)
		d.curX, d.curY = px, py
		evType := C.kCGEventMouseMoved
		if d.leftDown {
			evType = C.kCGEventLeftMouseDragged
		}
		C.postMouseEvent(C.CGEventType(evType), C.double(px), C.double(py), C.kCGMouseButtonLeft)
		return nil

	case "rmove":
		px, py := StepCursor(d.curX, d.curY, ev.DX, ev.DY, w, h)
		d.curX, d.curY = px, py
		evType := C.kCGEventMouseMoved
		if d.leftDown {
			evType = C.kCGEventLeftMouseDragged
		}
		C.postMouseEvent(C.CGEventType(evType), C.double(px), C.double(py), C.kCGMouseButtonLeft)
		return nil

	case "mousedown":
		px, py := resolvePos()
		downType, _, btn, err := darwinButtonTypes(ev.Button)
		if err != nil {
			return err
		}
		if btn == C.kCGMouseButtonLeft {
			d.leftDown = true
		}
		C.postMouseEvent(C.kCGEventMouseMoved, C.double(px), C.double(py), btn)
		C.postMouseEvent(downType, C.double(px), C.double(py), btn)
		return nil

	case "mouseup":
		px, py := resolvePos()
		_, upType, btn, err := darwinButtonTypes(ev.Button)
		if err != nil {
			return err
		}
		if btn == C.kCGMouseButtonLeft {
			d.leftDown = false
		}
		C.postMouseEvent(upType, C.double(px), C.double(py), btn)
		return nil

	case "click":
		px, py := resolvePos()
		downType, upType, btn, err := darwinButtonTypes(ev.Button)
		if err != nil {
			return err
		}
		C.postMouseEvent(C.kCGEventMouseMoved, C.double(px), C.double(py), btn)
		C.postMouseEvent(downType, C.double(px), C.double(py), btn)
		C.postMouseEvent(upType, C.double(px), C.double(py), btn)
		return nil

	case "scroll":
		px, py := resolvePos()
		C.postMouseEvent(C.kCGEventMouseMoved, C.double(px), C.double(py), C.kCGMouseButtonLeft)
		C.postScrollEvent(C.int32_t(ev.DeltaY * 3))
		return nil

	case "key":
		code, shift, ok := mapDarwinKeyCode(ev.Key)
		if !ok {
			return fmt.Errorf("unsupported key: %q", ev.Key)
		}
		down := 0
		if ev.Down {
			down = 1
		}
		var flags C.CGEventFlags
		if shift {
			flags = C.kCGEventFlagMaskShift
		}
		C.postKeyEvent(code, C.int(down), flags)
		return nil

	default:
		return fmt.Errorf("unsupported event type: %q", ev.Type)
	}
}

var darwinNamedKeys = map[string]C.CGKeyCode{
	"enter":      0x24,
	"return":     0x24,
	"tab":        0x30,
	" ":          0x31,
	"space":      0x31,
	"backspace":  0x33,
	"escape":     0x35,
	"esc":        0x35,
	"command":    0x37,
	"meta":       0x37,
	"shift":      0x38,
	"alt":        0x3A,
	"option":     0x3A,
	"control":    0x3B,
	"ctrl":       0x3B,
	"arrowleft":  0x7B,
	"arrowright": 0x7C,
	"arrowdown":  0x7D,
	"arrowup":    0x7E,
}

var darwinASCIIKeys = map[byte]struct {
	code  C.CGKeyCode
	shift bool
}{
	'a': {0x00, false}, 's': {0x01, false}, 'd': {0x02, false}, 'f': {0x03, false},
	'h': {0x04, false}, 'g': {0x05, false}, 'z': {0x06, false}, 'x': {0x07, false},
	'c': {0x08, false}, 'v': {0x09, false}, 'b': {0x0B, false}, 'q': {0x0C, false},
	'w': {0x0D, false}, 'e': {0x0E, false}, 'r': {0x0F, false}, 'y': {0x10, false},
	't': {0x11, false}, '1': {0x12, false}, '2': {0x13, false}, '3': {0x14, false},
	'4': {0x15, false}, '6': {0x16, false}, '5': {0x17, false}, '=': {0x18, false},
	'9': {0x19, false}, '7': {0x1A, false}, '-': {0x1B, false}, '8': {0x1C, false},
	'0': {0x1D, false}, ']': {0x1E, false}, 'o': {0x1F, false}, 'u': {0x20, false},
	'[': {0x21, false}, 'i': {0x22, false}, 'p': {0x23, false}, 'l': {0x25, false},
	'j': {0x26, false}, '\'': {0x27, false}, 'k': {0x28, false}, ';': {0x29, false},
	'\\': {0x2A, false}, ',': {0x2B, false}, '/': {0x2C, false}, 'n': {0x2D, false},
	'm': {0x2E, false}, '.': {0x2F, false}, '`': {0x32, false},
	'!': {0x12, true}, '@': {0x13, true}, '#': {0x14, true}, '$': {0x15, true},
	'^': {0x16, true}, '%': {0x17, true}, '+': {0x18, true}, '(': {0x19, true},
	'&': {0x1A, true}, '_': {0x1B, true}, '*': {0x1C, true}, ')': {0x1D, true},
	'}': {0x1E, true}, '{': {0x21, true}, '"': {0x27, true}, ':': {0x29, true},
	'|': {0x2A, true}, '<': {0x2B, true}, '?': {0x2C, true}, '>': {0x2F, true},
	'~': {0x32, true},
}

func mapDarwinKeyCode(key string) (C.CGKeyCode, bool, bool) {
	if code, ok := darwinNamedKeys[strings.ToLower(key)]; ok {
		return code, false, true
	}
	if len(key) == 1 {
		b := key[0]
		if b >= 'A' && b <= 'Z' {
			entry, ok := darwinASCIIKeys[b+('a'-'A')]
			return entry.code, true, ok
		}
		entry, ok := darwinASCIIKeys[b]
		return entry.code, entry.shift, ok
	}
	return 0, false, false
}
