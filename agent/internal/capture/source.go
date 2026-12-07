package capture

import "context"

// VideoSource streams encoded H.264 NAL units.
type VideoSource interface {
	Start(ctx context.Context) (<-chan []byte, error)
}
