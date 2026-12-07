//go:build windows

package input

import (
	"fmt"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

const (
	smCXScreen = 0
	smCYScreen = 1

	inputMouse    = 0
	inputKeyboard = 1

	mouseEventFMove       = 0x0001
	mouseEventFLeftDown   = 0x0002
	mouseEventFLeftUp     = 0x0004
	mouseEventFRightDown  = 0x0008
	mouseEventFRightUp    = 0x0010
	mouseEventFMiddleDown = 0x0020
	mouseEventFMiddleUp   = 0x0040
	mouseEventFWheel      = 0x0800
	mouseEventFAbsolute   = 0x8000

	keyEventFKeyUp = 0x0002
)

var (
	user32               = syscall.NewLazyDLL("user32.dll")
	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	procSendInput        = user32.NewProc("SendInput")
)

type mouseInput struct {
	dx          int32
	dy          int32
	mouseData   uint32
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

type keybdInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
	// Pad to match mouseInput size in the Windows INPUT union.
	_ [8]byte
}

type winMouseInput struct {
	inputType uint32
	mi        mouseInput
}

type winKeybdInput struct {
	inputType uint32
	ki        keybdInput
}

type windowsInjector struct {
	mu          sync.Mutex
	curX        int
	curY        int
	initialized bool
}

// NewInjector returns a Windows user32.dll-backed input injector.
func NewInjector() Injector {
	return &windowsInjector{}
}

func (w *windowsInjector) screenSize() (int, int) {
	cx, _, _ := procGetSystemMetrics.Call(uintptr(smCXScreen))
	cy, _, _ := procGetSystemMetrics.Call(uintptr(smCYScreen))
	return int(cx), int(cy)
}

func toAbsoluteCoords(px, py, width, height int) (int32, int32) {
	var absX, absY int32
	if width > 1 {
		absX = int32((px * 65535) / (width - 1))
	}
	if height > 1 {
		absY = int32((py * 65535) / (height - 1))
	}
	return absX, absY
}

func sendMouseInputs(inputs ...winMouseInput) error {
	if len(inputs) == 0 {
		return nil
	}
	ret, _, err := procSendInput.Call(
		uintptr(len(inputs)),
		uintptr(unsafe.Pointer(&inputs[0])),
		unsafe.Sizeof(inputs[0]),
	)
	if ret == 0 {
		return fmt.Errorf("SendInput failed: %w", err)
	}
	return nil
}

func sendKeybdInput(input winKeybdInput) error {
	ret, _, err := procSendInput.Call(
		1,
		uintptr(unsafe.Pointer(&input)),
		unsafe.Sizeof(input),
	)
	if ret == 0 {
		return fmt.Errorf("SendInput failed: %w", err)
	}
	return nil
}

func windowsButtonFlags(button string) (uint32, uint32, error) {
	switch button {
	case "", "left":
		return mouseEventFLeftDown, mouseEventFLeftUp, nil
	case "right":
		return mouseEventFRightDown, mouseEventFRightUp, nil
	case "middle":
		return mouseEventFMiddleDown, mouseEventFMiddleUp, nil
	default:
		return 0, 0, fmt.Errorf("unsupported mouse button: %q", button)
	}
}

func (w *windowsInjector) Inject(ev Event) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	sw, sh := w.screenSize()
	if !w.initialized {
		w.curX = sw / 2
		w.curY = sh / 2
		w.initialized = true
	}

	resolveAbs := func() (int32, int32) {
		if !ev.UseCursor {
			w.curX, w.curY = ScaleCoords(ev.X, ev.Y, sw, sh)
		}
		return toAbsoluteCoords(w.curX, w.curY, sw, sh)
	}

	switch ev.Type {
	case "move":
		w.curX, w.curY = ScaleCoords(ev.X, ev.Y, sw, sh)
		absX, absY := toAbsoluteCoords(w.curX, w.curY, sw, sh)
		return sendMouseInputs(winMouseInput{
			inputType: inputMouse,
			mi: mouseInput{
				dx:      absX,
				dy:      absY,
				dwFlags: mouseEventFMove | mouseEventFAbsolute,
			},
		})

	case "rmove":
		w.curX, w.curY = StepCursor(w.curX, w.curY, ev.DX, ev.DY, sw, sh)
		absX, absY := toAbsoluteCoords(w.curX, w.curY, sw, sh)
		return sendMouseInputs(winMouseInput{
			inputType: inputMouse,
			mi: mouseInput{
				dx:      absX,
				dy:      absY,
				dwFlags: mouseEventFMove | mouseEventFAbsolute,
			},
		})

	case "mousedown":
		absX, absY := resolveAbs()
		downFlag, _, err := windowsButtonFlags(ev.Button)
		if err != nil {
			return err
		}
		return sendMouseInputs(
			winMouseInput{
				inputType: inputMouse,
				mi:        mouseInput{dx: absX, dy: absY, dwFlags: mouseEventFMove | mouseEventFAbsolute},
			},
			winMouseInput{
				inputType: inputMouse,
				mi:        mouseInput{dx: absX, dy: absY, dwFlags: downFlag | mouseEventFAbsolute},
			},
		)

	case "mouseup":
		absX, absY := resolveAbs()
		_, upFlag, err := windowsButtonFlags(ev.Button)
		if err != nil {
			return err
		}
		return sendMouseInputs(winMouseInput{
			inputType: inputMouse,
			mi:        mouseInput{dx: absX, dy: absY, dwFlags: upFlag | mouseEventFAbsolute},
		})

	case "click":
		absX, absY := resolveAbs()
		downFlag, upFlag, err := windowsButtonFlags(ev.Button)
		if err != nil {
			return err
		}
		return sendMouseInputs(
			winMouseInput{
				inputType: inputMouse,
				mi: mouseInput{
					dx:      absX,
					dy:      absY,
					dwFlags: mouseEventFMove | mouseEventFAbsolute,
				},
			},
			winMouseInput{
				inputType: inputMouse,
				mi: mouseInput{
					dx:      absX,
					dy:      absY,
					dwFlags: downFlag | mouseEventFAbsolute,
				},
			},
			winMouseInput{
				inputType: inputMouse,
				mi: mouseInput{
					dx:      absX,
					dy:      absY,
					dwFlags: upFlag | mouseEventFAbsolute,
				},
			},
		)

	case "scroll":
		absX, absY := resolveAbs()
		return sendMouseInputs(
			winMouseInput{
				inputType: inputMouse,
				mi: mouseInput{
					dx:      absX,
					dy:      absY,
					dwFlags: mouseEventFMove | mouseEventFAbsolute,
				},
			},
			winMouseInput{
				inputType: inputMouse,
				mi: mouseInput{
					mouseData: uint32(int32(ev.DeltaY * 3)),
					dwFlags:   mouseEventFWheel,
				},
			},
		)

	case "key":
		vk, ok := mapWindowsVK(ev.Key)
		if !ok {
			return fmt.Errorf("unsupported key: %q", ev.Key)
		}
		var flags uint32
		if !ev.Down {
			flags = keyEventFKeyUp
		}
		return sendKeybdInput(winKeybdInput{
			inputType: inputKeyboard,
			ki: keybdInput{
				wVk:     vk,
				dwFlags: flags,
			},
		})

	default:
		return fmt.Errorf("unsupported event type: %q", ev.Type)
	}
}

var windowsNamedVK = map[string]uint16{
	"backspace":  0x08,
	"tab":        0x09,
	"enter":      0x0D,
	"return":     0x0D,
	"shift":      0x10,
	"control":    0x11,
	"ctrl":       0x11,
	"alt":        0x12,
	"option":     0x12,
	"escape":     0x1B,
	"esc":        0x1B,
	" ":          0x20,
	"space":      0x20,
	"arrowleft":  0x25,
	"arrowup":    0x26,
	"arrowright": 0x27,
	"arrowdown":  0x28,
	"meta":       0x5B,
	"command":    0x5B,
}

var windowsPunctVK = map[byte]uint16{
	';':  0xBA,
	'=':  0xBB,
	',':  0xBC,
	'-':  0xBD,
	'.':  0xBE,
	'/':  0xBF,
	'`':  0xC0,
	'[':  0xDB,
	'\\': 0xDC,
	']':  0xDD,
	'\'': 0xDE,
}

func mapWindowsVK(key string) (uint16, bool) {
	if vk, ok := windowsNamedVK[strings.ToLower(key)]; ok {
		return vk, true
	}
	if len(key) == 1 {
		b := key[0]
		if b >= 'a' && b <= 'z' {
			return uint16(b - ('a' - 'A')), true
		}
		if (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') {
			return uint16(b), true
		}
		if vk, ok := windowsPunctVK[b]; ok {
			return vk, true
		}
	}
	return 0, false
}
