package genmedia

import (
	"encoding/binary"
	"strings"
	"testing"
)

func TestRejectReferencesAndBadHeaders(t *testing.T) {
	for _, v := range []asset{
		{"../a.png", "", "output"}, {"a.png", "../../x", "output"}, {"a.png", "../b", "output"}, {"a.png", "d\\foo", "output"}, {"a.png", "img", "temp"}, {"https://example.invalid", "", "output"}, {"a.png", "%2f", "output"},
	} {
		if v.valid() {
			t.Fatal(v)
		}
	}
	if !(asset{"out_00001_.png", "2026/内网", "output"}).valid() {
		t.Fatal("private output")
	}
	for _, k := range []string{"image", "music", "video", "model3d", "edit", "tts", "stt"} {
		if _, e := Check(k, nil); e == nil {
			t.Fatal(k)
		}
	}
	for _, k := range []string{"image", "music", "video", "model3d", "edit", "tts"} {
		if _, e := Check(k, []byte("<html>active</html>")); e == nil {
			t.Fatal(k)
		}
	}
	if _, e := Check("stt", []byte("a\x00b")); e == nil {
		t.Fatal("NUL byte")
	}
	if _, e := Check("stt", []byte(strings.Repeat("a", 128<<10+1))); e == nil {
		t.Fatal("oversized text")
	}
	if internalOnly(map[string]any{"images": []any{map[string]any{"uri": "external"}}}, 0) || internalOnly(map[string]any{"extensions": nil}, 0) {
		t.Fatal("external reference")
	}
}
func TestMP3RejectTruncated(t *testing.T) {
	header := []byte{0xff, 0xfb, 0x90, 0x00}
	if mp3(append(header, make([]byte, 50)...)) || !mp3(append(header, make([]byte, 415)...)) {
		t.Fatal("mp3 header")
	}
	if mp3(append([]byte("ID3\x04\x00\x00\x7f\x7f\x7f\x7f"), header...)) {
		t.Fatal("id3 bounds")
	}
}
func FuzzBoundedContainers(f *testing.F) {
	f.Add([]byte("glTF\x02\x00\x00\x00"))
	f.Add([]byte("\x00\x00\x00\x18ftypmp42"))
	f.Add([]byte("RIFF\x24\x00\x00\x00WAVEfmt "))
	f.Add([]byte("ID3\x03\x00\x00"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 1<<16 {
			return
		}
		b = append([]byte(nil), b...)
		if len(b) > 44 {
			le := binary.LittleEndian
			copy(b, "RIFF")
			le.PutUint32(b[4:], uint32(len(b)-8))
			copy(b[8:], "WAVE")
			_ = wave(b)
			copy(b, "glTF")
			le.PutUint32(b[4:], 2)
			le.PutUint32(b[8:], uint32(len(b)))
			copy(b[16:], "JSON")
			_ = binaryModel(b)
			copy(b, "\x00\x00\x00\x18ftypmp42")
			_ = movie(b)
		}
		_ = mp3(b)
	})
}
