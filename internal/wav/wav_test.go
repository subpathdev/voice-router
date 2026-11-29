package wav

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/subpathdev/voice-router/internal/speech"
)

func TestEncode(t *testing.T) {
	rate, _ := speech.ParseSampleRate(22050)
	a, err := speech.NewAudio(rate, []byte{1, 0, 2, 0, 3, 0})
	if err != nil {
		t.Fatal(err)
	}
	got := Encoder{}.Encode(a)

	want := new(bytes.Buffer)
	want.WriteString("RIFF")
	_ = binary.Write(want, binary.LittleEndian, uint32(36+6))
	want.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(1), uint32(22050), uint32(44100), uint16(2), uint16(16)} {
		_ = binary.Write(want, binary.LittleEndian, v)
	}
	want.WriteString("data")
	_ = binary.Write(want, binary.LittleEndian, uint32(6))
	want.Write([]byte{1, 0, 2, 0, 3, 0})

	if !bytes.Equal(got, want.Bytes()) {
		t.Errorf("Encode\n got % x\nwant % x", got, want.Bytes())
	}
	if (Encoder{}).ContentType() != "audio/wav" {
		t.Error("content type")
	}
}
