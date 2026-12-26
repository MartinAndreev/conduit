// Package audio abstracts local microphone capture and speaker WAV playback for
// the Conduit speech sidecar. The production build (`-tags malgo`) uses
// github.com/gen2brain/malgo (miniaudio) on macOS, Windows, and Linux.
package audio

import "context"

// IO owns local audio device capture and playback.
type IO interface {
	BackendName() string
	MalgoSupported() bool
	StartCapture(ctx context.Context) error
	StopCapture() ([]byte, error)
	PlayWAV(ctx context.Context, wavBytes []byte) error
	StopPlayback() error
	Close() error
}
