// Package wav writes audio as a RIFF WAVE file (PCM, 16-bit, mono).
package wav

import (
	"encoding/binary"

	"github.com/subpathdev/voice-router/internal/speech"
)

const headerSize = 44

// Encoder writes WAV files. It has no state; the zero value is ready to use.
type Encoder struct{}

// Encode returns a complete WAV file with the audio's samples.
func (Encoder) Encode(a speech.Audio) []byte {
	pcm := a.PCM()
	rate := uint32(a.Rate().Hz())
	const channels, bits = 1, 16
	out := make([]byte, headerSize, headerSize+len(pcm))
	copy(out[0:], "RIFF")
	binary.LittleEndian.PutUint32(out[4:], uint32(36+len(pcm)))
	copy(out[8:], "WAVE")
	copy(out[12:], "fmt ")
	binary.LittleEndian.PutUint32(out[16:], 16) // fmt chunk size
	binary.LittleEndian.PutUint16(out[20:], 1)  // PCM
	binary.LittleEndian.PutUint16(out[22:], channels)
	binary.LittleEndian.PutUint32(out[24:], rate)
	binary.LittleEndian.PutUint32(out[28:], rate*channels*bits/8) // byte rate
	binary.LittleEndian.PutUint16(out[32:], channels*bits/8)      // block align
	binary.LittleEndian.PutUint16(out[34:], bits)
	copy(out[36:], "data")
	binary.LittleEndian.PutUint32(out[40:], uint32(len(pcm)))
	return append(out, pcm...)
}

// ContentType is the MIME type of the files Encode writes.
func (Encoder) ContentType() string { return "audio/wav" }
