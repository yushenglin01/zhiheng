package genmedia

import "encoding/binary"

// Opus admits one complete, ordered mono/stereo Ogg Opus stream. Enforce page
// boundaries and checksums before any bytes reach a speech provider.
func Opus(data []byte) bool {
	var serial uint32
	var page, packet, packetLen int
	var prefix [19]byte
	for len(data) > 0 {
		if len(data) < 28 || string(data[:4]) != "OggS" || data[4] != 0 || data[5]&248 != 0 || page >= 20000 {
			return false
		}
		flags := data[5]
		if (page == 0) != (flags&2 != 0) || (packetLen > 0) != (flags&1 != 0) {
			return false
		}
		if page == 0 {
			serial = binary.LittleEndian.Uint32(data[14:])
		}
		if binary.LittleEndian.Uint32(data[14:]) != serial || int(binary.LittleEndian.Uint32(data[18:])) != page {
			return false
		}
		n := int(data[26])
		p := 27 + n
		if n == 0 || len(data) < p {
			return false
		}
		for _, v := range data[27:p] {
			end := p + int(v)
			if end > len(data) {
				return false
			}
			if packetLen < len(prefix) {
				copy(prefix[packetLen:], data[p:end])
			}
			packetLen += int(v)
			p = end
			if packetLen > 65536 {
				return false
			}
			if v < 255 {
				switch packet {
				case 0:
					if packetLen != 19 || string(prefix[:8]) != "OpusHead" || prefix[8] != 1 || prefix[9] < 1 || prefix[9] > 2 || prefix[18] != 0 {
						return false
					}
				case 1:
					if packetLen < 16 || string(prefix[:8]) != "OpusTags" {
						return false
					}
				default:
					if packetLen < 1 || packetLen > 1275 {
						return false
					}
				}
				packet++
				packetLen = 0
			}
		}
		if (flags&4 != 0) != (p == len(data)) || page == 0 && (packet != 1 || packetLen != 0) {
			return false
		}
		var crc uint32
		for i, b := range data[:p] {
			if i < 22 || i > 25 {
				crc ^= uint32(b) << 24
			}
			for j := 0; j < 8; j++ {
				if crc>>31 != 0 {
					crc = crc<<1 ^ 0x04c11db7
				} else {
					crc <<= 1
				}
			}
		}
		if crc != binary.LittleEndian.Uint32(data[22:]) {
			return false
		}
		data = data[p:]
		page++
	}
	return page > 1 && packet >= 3 && packetLen == 0
}
