package input

import (
	"math"
	"testing"
)

func TestScaleCoordsClampsAndScales(t *testing.T) {
	x, y := ScaleCoords(0.5, 0.25, 1920, 1080)
	if x != 960 || y != 270 {
		t.Fatalf("got (%d, %d), want (960, 270)", x, y)
	}

	x, y = ScaleCoords(-0.5, 1.5, 1920, 1080)
	if x != 0 || y != 1079 {
		t.Fatalf("clamped got (%d, %d), want (0, 1079)", x, y)
	}

	x, y = ScaleCoords(1.0, 1.0, 1920, 1080)
	if x != 1919 || y != 1079 {
		t.Fatalf("max edge got (%d, %d), want (1919, 1079)", x, y)
	}

	x, y = ScaleCoords(math.NaN(), 0.5, 1920, 1080)
	if x != 0 || y != 540 {
		t.Fatalf("NaN got (%d, %d), want (0, 540)", x, y)
	}

	x, y = ScaleCoords(0.5, 0.5, 0, 1080)
	if x != 0 || y != 0 {
		t.Fatalf("zero width got (%d, %d), want (0, 0)", x, y)
	}
}

func TestParseEvent(t *testing.T) {
	ev, err := ParseEvent([]byte(`{"type":"click","x":0.5,"y":0.5,"button":"left"}`))
	if err != nil {
		t.Fatalf("ParseEvent() error = %v", err)
	}
	if ev.Type != "click" || ev.X != 0.5 || ev.Y != 0.5 || ev.Button != "left" {
		t.Fatalf("unexpected event: %+v", ev)
	}

	scrollEv, err := ParseEvent([]byte(`{"type":"scroll","x":0.2,"y":0.8,"deltaY":-120}`))
	if err != nil {
		t.Fatalf("ParseEvent(scroll) error = %v", err)
	}
	if scrollEv.Type != "scroll" || scrollEv.DeltaY != -120 {
		t.Fatalf("unexpected scroll event: %+v", scrollEv)
	}

	keyEv, err := ParseEvent([]byte(`{"type":"key","key":"Enter","down":true}`))
	if err != nil {
		t.Fatalf("ParseEvent(key) error = %v", err)
	}
	if keyEv.Type != "key" || keyEv.Key != "Enter" || !keyEv.Down {
		t.Fatalf("unexpected key event: %+v", keyEv)
	}

	if _, err := ParseEvent([]byte(`{"x":0.5}`)); err == nil {
		t.Fatalf("expected error for missing event type")
	}

	if _, err := ParseEvent([]byte(`{invalid`)); err == nil {
		t.Fatalf("expected error for invalid JSON")
	}
}
