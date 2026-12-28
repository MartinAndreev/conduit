// Package wav provides minimal, dependency-free PCM16 WAV encoding, decoding,
// and duration estimation for the Conduit speech sidecar.
package wav

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"time"
)

// Format describes a decoded PCM WAV header.
type Format struct {
	SampleRate    uint32
	Channels      uint16
	BitsPerSample uint16
	PCM           []byte
}

// EncodePCM16 wraps raw little-endian 16-bit PCM samples in a standard RIFF WAV container.
func EncodePCM16(pcm []byte, sampleRate uint32, channels uint16) []byte {
	if sampleRate == 0 {
		sampleRate = 16000
	}
	if channels == 0 {
		channels = 1
	}
	const bitsPerSample = 16
	byteRate := sampleRate * uint32(channels) * bitsPerSample / 8
	blockAlign := channels * bitsPerSample / 8
	dataSize := uint32(len(pcm))
	riffSize := 36 + dataSize

	var buf bytes.Buffer
	buf.Grow(44 + len(pcm))
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, riffSize)
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16)) // PCM fmt chunk size
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))  // PCM format
	_ = binary.Write(&buf, binary.LittleEndian, channels)
	_ = binary.Write(&buf, binary.LittleEndian, sampleRate)
	_ = binary.Write(&buf, binary.LittleEndian, byteRate)
	_ = binary.Write(&buf, binary.LittleEndian, blockAlign)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(bitsPerSample))
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, dataSize)
	buf.Write(pcm)
	return buf.Bytes()
}

// DecodePCM parses a standard RIFF WAVE byte slice and returns its format and PCM payload.
func DecodePCM(raw []byte) (Format, error) {
	if len(raw) < 44 || string(raw[0:4]) != "RIFF" || string(raw[8:12]) != "WAVE" {
		return Format{}, errors.New("invalid WAV header")
	}
	var out Format
	var gotFmt, gotData bool
	offset := 12
	for offset+8 <= len(raw) {
		chunkID := string(raw[offset : offset+4])
		chunkSize := int(binary.LittleEndian.Uint32(raw[offset+4 : offset+8]))
		offset += 8
		if chunkSize < 0 || offset+chunkSize > len(raw) {
			return Format{}, fmt.Errorf("truncated WAV chunk %q", chunkID)
		}
		chunk := raw[offset : offset+chunkSize]
		switch chunkID {
		case "fmt ":
			if len(chunk) < 16 {
				return Format{}, errors.New("invalid WAV fmt chunk")
			}
			audioFmt := binary.LittleEndian.Uint16(chunk[0:2])
			if audioFmt != 1 {
				return Format{}, fmt.Errorf("unsupported WAV audio format %d (expected PCM=1)", audioFmt)
			}
			out.Channels = binary.LittleEndian.Uint16(chunk[2:4])
			out.SampleRate = binary.LittleEndian.Uint32(chunk[4:8])
			out.BitsPerSample = binary.LittleEndian.Uint16(chunk[14:16])
			gotFmt = true
		case "data":
			out.PCM = make([]byte, len(chunk))
			copy(out.PCM, chunk)
			gotData = true
		}
		offset += chunkSize
		if chunkSize%2 == 1 && offset < len(raw) {
			offset++
		}
	}
	if !gotFmt || !gotData {
		return Format{}, errors.New("WAV missing fmt or data chunk")
	}
	if out.SampleRate == 0 || out.Channels == 0 || out.BitsPerSample == 0 {
		return Format{}, errors.New("WAV has zero sample rate, channels, or bit depth")
	}
	return out, nil
}

// Duration returns the playback duration of the decoded WAV payload.
func (f Format) Duration() time.Duration {
	bytesPerSec := float64(f.SampleRate) * float64(f.Channels) * float64(f.BitsPerSample) / 8.0
	if bytesPerSec <= 0 {
		return 0
	}
	return time.Duration(float64(len(f.PCM)) / bytesPerSec * float64(time.Second))
}
