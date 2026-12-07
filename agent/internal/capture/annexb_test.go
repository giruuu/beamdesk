package capture

import (
	"bytes"
	"context"
	"io"
	"reflect"
	"testing"
)

func TestSplitNALUnits_MixedStartCodes(t *testing.T) {
	// SPS (4-byte start code), PPS (4-byte), IDR slice (3-byte), P-slice (3-byte).
	stream := []byte{
		0x00, 0x00, 0x00, 0x01, 0x67, 0x42, 0xe0, 0x1f,
		0x00, 0x00, 0x00, 0x01, 0x68, 0xce, 0x3c, 0x80,
		0x00, 0x00, 0x01, 0x65, 0x88, 0x84, 0x21,
		0x00, 0x00, 0x01, 0x41, 0x9a, 0x02,
	}

	want := [][]byte{
		{0x67, 0x42, 0xe0, 0x1f},
		{0x68, 0xce, 0x3c, 0x80},
		{0x65, 0x88, 0x84, 0x21},
		{0x41, 0x9a, 0x02},
	}

	got := SplitNALUnits(stream)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SplitNALUnits() = %x, want %x", got, want)
	}
}

func TestSplitNALUnits_EdgeCases(t *testing.T) {
	if got := SplitNALUnits(nil); len(got) != 0 {
		t.Fatalf("expected empty for nil input, got %v", got)
	}
	if got := SplitNALUnits([]byte{0x11, 0x22, 0x33}); len(got) != 0 {
		t.Fatalf("expected empty when no start codes present, got %v", got)
	}

	// Leading garbage before first start code and consecutive start codes.
	stream := []byte{
		0xff, 0xee,
		0x00, 0x00, 0x01,
		0x00, 0x00, 0x00, 0x01, 0x67, 0x01,
		0x00, 0x00, 0x01, 0x65, 0x02,
	}
	want := [][]byte{
		{0x67, 0x01},
		{0x65, 0x02},
	}
	got := SplitNALUnits(stream)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SplitNALUnits() = %x, want %x", got, want)
	}
}

func TestStreamNALUnits_ChunkedStartCodes(t *testing.T) {
	// Verify streaming reader splits NAL units even when start codes span reads.
	pr, pw := io.Pipe()
	ch := make(chan []byte, 8)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go streamNALUnits(ctx, pr, ch, nil)

	chunks := [][]byte{
		{0x00, 0x00},
		{0x00, 0x01, 0x67, 0x42},
		{0x00, 0x00, 0x01},
		{0x68, 0xce},
		{0x00, 0x00, 0x00},
		{0x01, 0x65, 0x88, 0x84},
	}
	go func() {
		for _, c := range chunks {
			_, _ = pw.Write(c)
		}
		_ = pw.Close()
	}()

	var got [][]byte
	for nal := range ch {
		got = append(got, nal)
	}

	want := [][]byte{
		{0x67, 0x42},
		{0x68, 0xce},
		{0x65, 0x88, 0x84},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d NAL units, want %d: %x", len(got), len(want), got)
	}
	for i := range want {
		if !bytes.Equal(got[i], want[i]) {
			t.Fatalf("NAL[%d] = %x, want %x", i, got[i], want[i])
		}
	}
}
