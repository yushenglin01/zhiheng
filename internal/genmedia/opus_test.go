package genmedia

import (
	"encoding/binary"
	"testing"
)

func TestOpusContainer(t *testing.T) {
	page := func(flags, seq byte, payload []byte) []byte {
		data := make([]byte, 28)
		copy(data, "OggS")
		data[5] = flags
		data[14] = 1
		data[18] = seq
		data[26] = 1
		data[27] = byte(len(payload))
		data = append(data, payload...)
		var crc uint32
		for _, b := range data {
			for j := 7; j >= 0; j-- {
				msb := crc >> 31
				crc <<= 1
				if msb != uint32((b>>j)&1) {
					crc ^= 0x04c11db7
				}
			}
		}
		binary.LittleEndian.PutUint32(data[22:], crc)
		return data
	}
	head := page(2, 0, append([]byte("OpusHead"), 1, 1, 56, 1, 128, 187, 0, 0, 0, 0, 0))
	tags := page(0, 1, append([]byte("OpusTags"), make([]byte, 8)...))
	audio := page(4, 2, []byte{0xf8, 0xff, 0xfe})
	raw := append(append(head, tags...), audio...)
	if !Opus(raw) || Opus(raw[:len(raw)-1]) || Opus(raw[len(head):]) {
		t.Fatal("container boundary check")
	}
	raw[len(raw)-1] ^= 1
	if Opus(raw) {
		t.Fatal("corrupt page")
	}
}
