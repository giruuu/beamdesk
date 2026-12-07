package input

import (
	"encoding/json"
	"errors"
	"math"
)

// Event represents a normalized remote input event sent by the client.
type Event struct {
	Type      string  `json:"type"`
	X         float64 `json:"x,omitempty"`
	Y         float64 `json:"y,omitempty"`
	DX        float64 `json:"dx,omitempty"`
	DY        float64 `json:"dy,omitempty"`
	UseCursor bool    `json:"useCursor,omitempty"`
	Button    string  `json:"button,omitempty"`
	DeltaY    float64 `json:"deltaY,omitempty"`
	Key       string  `json:"key,omitempty"`
	Down      bool    `json:"down,omitempty"`
}

// ParseEvent decodes a JSON-encoded input event and validates required fields.
func ParseEvent(raw []byte) (Event, error) {
	var ev Event
	if err := json.Unmarshal(raw, &ev); err != nil {
		return Event{}, err
	}
	if ev.Type == "" {
		return Event{}, errors.New("missing event type")
	}
	return ev, nil
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// ScaleCoords clamps normalized coordinates (x, y) to [0, 1] and scales them
// to pixel coordinates in [0, width-1] and [0, height-1].
func ScaleCoords(x, y float64, width, height int) (int, int) {
	if width <= 0 || height <= 0 {
		return 0, 0
	}
	x = clamp01(x)
	y = clamp01(y)

	px := int(x * float64(width))
	py := int(y * float64(height))
	if px >= width {
		px = width - 1
	}
	if py >= height {
		py = height - 1
	}
	return px, py
}

// StepCursor applies normalized relative deltas (dx, dy) to the current pixel
// coordinates and clamps the result within [0, width-1] x [0, height-1].
func StepCursor(curX, curY int, dx, dy float64, width, height int) (int, int) {
	if width <= 0 || height <= 0 {
		return 0, 0
	}
	if math.IsNaN(dx) || math.IsInf(dx, 0) {
		dx = 0
	}
	if math.IsNaN(dy) || math.IsInf(dy, 0) {
		dy = 0
	}
	nx := curX + int(math.Round(dx*float64(width)))
	ny := curY + int(math.Round(dy*float64(height)))
	if nx < 0 {
		nx = 0
	} else if nx >= width {
		nx = width - 1
	}
	if ny < 0 {
		ny = 0
	} else if ny >= height {
		ny = height - 1
	}
	return nx, ny
}
