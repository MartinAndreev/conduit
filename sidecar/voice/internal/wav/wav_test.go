package wav

import (
	"testing"
	"time"
)

func TestEncodeDecodeRoundTrip(t *testing.T) {
	// 0.5 seconds of 16kHz mono PCM16 = 16000 bytes.
	pcm := make([]byte, 16000)
	for i := 0; i < len(pcm); i += 2 {
		pcm[i] = byte(i % 251)
		pcm[i+1] = 0
	}
	raw := EncodePCM16(pcm, 16000, 1)
	decoded, err := DecodePCM(raw)
	if err != nil {
		t.Fatalf("DecodePCM failed: %v", err)
	}
	if decoded.SampleRate != 16000 || decoded.Channels != 1 || decoded.BitsPerSample != 16 {
		t.Fatalf("unexpected format: %+v", decoded)
	}
	if len(decoded.PCM) != len(pcm) {
		t.Fatalf("pcm len = %d, want %d", len(decoded.PCM), len(pcm))
	}
	if got := decoded.Duration(); got != 500*time.Millisecond {
		t.Fatalf("Duration = %v, want 500ms", got)
	}
}
