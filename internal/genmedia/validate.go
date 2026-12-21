// Package genmedia handles fixed, administrator-published intranet generation routes.
package genmedia

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"strings"
	"unicode/utf8"
)

const Max = 32 << 20

var Invalid = errors.New("invalid generated file")

type Output struct {
	Body      []byte
	MIME, Ext string
}

// Validate file signatures and structure independently of service-supplied names and MIME types.
// Never return external resources, HTML or SVG. Only one asset may be bound to a result.
func Check(kind string, b []byte) (Output, error) {
	if len(b) == 0 || len(b) > Max {
		return Output{}, Invalid
	}
	switch kind {
	case "edit", "image":
		c, f, e := image.DecodeConfig(bytes.NewReader(b))
		if e != nil || c.Width <= 0 || c.Height <= 0 || c.Width > 8192 || c.Height > 8192 || int64(c.Width)*int64(c.Height) > 16000000 {
			return Output{}, Invalid
		}
		im, _, e := image.Decode(bytes.NewReader(b))
		if e != nil {
			return Output{}, Invalid
		}
		var out bytes.Buffer
		// Drop untrusted ancillary metadata (including embedded prompts).
		if f == "png" {
			e = png.Encode(&out, im)
		} else if f == "jpeg" {
			e = jpeg.Encode(&out, im, &jpeg.Options{Quality: 95})
		} else {
			return Output{}, Invalid
		}
		if e == nil && out.Len() <= Max {
			return Output{out.Bytes(), "image/" + f, f}, nil
		}
	case "stt":
		if len(b) <= 128<<10 && utf8.Valid(b) && !bytes.ContainsRune(b, 0) && len(bytes.TrimSpace(b)) > 0 {
			return Output{b, "text/plain", "txt"}, nil
		}
	case "tts", "music":
		if Opus(b) {
			return Output{b, "audio/ogg", "opus"}, nil
		}
		if wave(b) {
			return Output{b, "audio/wav", "wav"}, nil
		}
		if mp3(b) {
			return Output{b, "audio/mpeg", "mp3"}, nil
		}
	case "video":
		if movie(b) {
			return Output{b, "video/mp4", "mp4"}, nil
		}
	case "model3d":
		if binaryModel(b) {
			return Output{b, "model/gltf-binary", "glb"}, nil
		}
	}
	return Output{}, Invalid
}
func wave(b []byte) bool {
	le := binary.LittleEndian
	if len(b) < 44 || string(b[:4]) != "RIFF" || int(le.Uint32(b[4:])) != len(b)-8 || string(b[8:12]) != "WAVE" {
		return false
	}
	format, body := false, false
	for b = b[12:]; len(b) > 0; {
		if len(b) < 8 {
			return false
		}
		n := int(le.Uint32(b[4:]))
		end := 8 + n + n%2
		if end > len(b) {
			return false
		}
		switch string(b[:4]) {
		case "fmt ":
			if n < 16 {
				return false
			}
			encoding, channels, hz := le.Uint16(b[8:]), le.Uint16(b[10:]), le.Uint32(b[12:])
			format = (encoding == 1 || encoding == 3 || encoding == 65534) && channels >= 1 && channels <= 8 && hz >= 8000 && hz <= 384000
		case "data":
			body = n > 0
		}
		b = b[end:]
	}
	return format && body
}
func mp3(b []byte) bool {
	if len(b) >= 10 && string(b[:3]) == "ID3" {
		n := 0
		for _, v := range b[6:10] {
			if v >= 128 {
				return false
			}
			n = n*128 + int(v)
		}
		if n > len(b)-10 {
			return false
		}
		b = b[10+n:]
	}
	if len(b) < 24 || b[0] != 255 || b[1]&0xe6 != 0xe2 || b[2]&12 == 12 || b[2]>>4 == 15 || b[2]>>4 == 0 {
		return false
	}
	version := b[1] >> 3 & 3
	if version == 1 {
		return false
	}
	rate := []int{44100, 48000, 32000}[b[2]>>2&3]
	kb := []int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}[b[2]>>4]
	if version != 3 {
		kb = []int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}[b[2]>>4]
		if version == 0 {
			rate /= 2
		}
	}
	return len(b) >= 144000*kb/rate+int(b[2]>>1&1)
}
func movie(b []byte) bool {
	if http.DetectContentType(b) != "video/mp4" {
		return false
	}
	moov, data := false, false
	for len(b) > 0 {
		if len(b) < 8 {
			return false
		}
		end := uint64(binary.BigEndian.Uint32(b))
		start := uint64(8)
		if end == 1 {
			if len(b) < 16 {
				return false
			}
			end = binary.BigEndian.Uint64(b[8:])
			start = 16
		} else if end == 0 {
			end = uint64(len(b))
		}
		if end < start || end > uint64(len(b)) {
			return false
		}
		switch string(b[4:8]) {
		case "moov":
			moov = end >= start+16 && bytes.Contains(b[start:end], []byte("mvhd"))
		case "mdat":
			data = end > start
		}
		b = b[end:]
	}
	return moov && data
}
func internalOnly(v any, depth int) bool {
	if depth > 48 {
		return false
	}
	switch node := v.(type) {
	case map[string]any:
		for key, sub := range node {
			if strings.EqualFold(key, "uri") || strings.EqualFold(key, "extensions") || !internalOnly(sub, depth+1) {
				return false
			}
		}
	case []any:
		for _, sub := range node {
			if !internalOnly(sub, depth+1) {
				return false
			}
		}
	}
	return true
}
func binaryModel(b []byte) bool {
	le := binary.LittleEndian
	if len(b) < 32 || string(b[:4]) != "glTF" || le.Uint32(b[4:]) != 2 || int(le.Uint32(b[8:])) != len(b) || string(b[16:20]) != "JSON" {
		return false
	}
	n := int(le.Uint32(b[12:]))
	if n%4 != 0 || n > 2<<20 || 20+n+8 >= len(b) || string(b[24+n:28+n]) != "BIN\x00" {
		return false
	}
	dataSize := int(le.Uint32(b[20+n:]))
	if dataSize%4 != 0 || dataSize != len(b)-28-n {
		return false
	}
	var file struct {
		Asset   struct{ Version string }
		Buffers []struct{ ByteLength int }
		Meshes  []struct {
			Primitives []struct{ Attributes map[string]int }
		}
		BufferViews []struct{ Buffer, ByteOffset, ByteLength int }
		Accessors   []struct{ Count int }
	}
	var tree map[string]any
	if json.Unmarshal(b[20:20+n], &tree) != nil || !internalOnly(tree, 0) || json.Unmarshal(b[20:20+n], &file) != nil {
		return false
	}
	if file.Asset.Version != "2.0" || len(file.Buffers) != 1 || len(file.Meshes) == 0 || len(file.BufferViews) == 0 {
		return false
	}
	size := file.Buffers[0].ByteLength
	if size <= 0 || size > dataSize || size < dataSize-3 {
		return false
	}
	for _, view := range file.BufferViews {
		if view.Buffer != 0 || view.ByteOffset < 0 || view.ByteLength <= 0 || view.ByteLength > size || view.ByteOffset > size-view.ByteLength {
			return false
		}
	}
	for _, mesh := range file.Meshes {
		if len(mesh.Primitives) == 0 {
			return false
		}
		for _, prim := range mesh.Primitives {
			p, ok := prim.Attributes["POSITION"]
			if !ok || p < 0 || p >= len(file.Accessors) || file.Accessors[p].Count <= 0 || file.Accessors[p].Count > 2000000 {
				return false
			}
		}
	}
	return true
}
