package channels

import (
	"bytes"
	"errors"
	"sort"
	"strconv"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

var protocolError = errors.New("invalid private channel protocol")

type frame struct {
	numbers [4]uint64
	headers map[string]string
	payload []byte
	logID   []byte
}

func putUint(b []byte, n protowire.Number, v uint64) []byte {
	return protowire.AppendVarint(protowire.AppendTag(b, n, protowire.VarintType), v)
}
func putBytes(b []byte, n protowire.Number, v []byte) []byte {
	return protowire.AppendBytes(protowire.AppendTag(b, n, protowire.BytesType), v)
}
func (f frame) encode() []byte {
	var raw []byte
	for i, n := range f.numbers {
		raw = putUint(raw, protowire.Number(i+1), n)
	}
	keys := []string{}
	for k := range f.headers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		raw = putBytes(raw, 5, putBytes(putBytes(nil, 1, []byte(k)), 2, []byte(f.headers[k])))
	}
	if f.payload != nil {
		raw = putBytes(raw, 8, f.payload)
	}
	if f.logID != nil {
		raw = putBytes(raw, 9, f.logID)
	}
	return raw
}
func parseHeader(b []byte) (string, string, error) {
	var fields [2]string
	for len(b) > 0 {
		n, t, l := protowire.ConsumeTag(b)
		if l < 0 || t != protowire.BytesType || n < 1 || n > 2 {
			return "", "", protocolError
		}
		s, z := protowire.ConsumeString(b[l:])
		if z < 0 || len(s) > 1024 {
			return "", "", protocolError
		}
		fields[n-1] = s
		b = b[l+z:]
	}
	if fields[0] == "" {
		return "", "", protocolError
	}
	return fields[0], fields[1], nil
}
func parseFrame(raw []byte) (frame, error) {
	f := frame{headers: map[string]string{}}
	mask := 0
	for len(raw) > 0 {
		n, t, l := protowire.ConsumeTag(raw)
		if l < 0 {
			return f, protocolError
		}
		raw = raw[l:]
		if t == protowire.VarintType && n >= 1 && n <= 4 {
			value, z := protowire.ConsumeVarint(raw)
			if z < 0 {
				return f, protocolError
			}
			f.numbers[n-1] = value
			mask |= 1 << (n - 1)
			raw = raw[z:]
			continue
		}
		if t != protowire.BytesType {
			return f, protocolError
		}
		v, z := protowire.ConsumeBytes(raw)
		if z < 0 {
			return f, protocolError
		}
		raw = raw[z:]
		switch n {
		case 5:
			k, value, e := parseHeader(v)
			if e != nil || len(f.headers) >= 32 {
				return f, protocolError
			}
			if _, ok := f.headers[k]; ok {
				return f, protocolError
			}
			f.headers[k] = value
		case 8:
			f.payload = v
		case 9:
			f.logID = v
		}
	}
	if mask != 15 || f.numbers[3] > 1 {
		return f, protocolError
	}
	return f, nil
}

type fragments struct {
	at    time.Time
	parts [][]byte
	total int
}
type assembler map[string]*fragments

func (g assembler) append(f frame) ([]byte, error) {
	count, e := strconv.Atoi(f.headers["sum"])
	if e != nil || count < 1 || count > 16 {
		return nil, protocolError
	}
	i, e := strconv.Atoi(f.headers["seq"])
	if e != nil || i < 0 || i >= count || len(f.payload) == 0 || len(f.payload) > 65536 {
		return nil, protocolError
	}
	if count == 1 {
		return f.payload, nil
	}
	id := f.headers["message_id"]
	for k, item := range g {
		if time.Since(item.at) > 20*time.Second {
			delete(g, k)
		}
	}
	if id == "" || len(g) > 32 {
		return nil, protocolError
	}
	v := g[id]
	if v == nil {
		v = &fragments{at: time.Now(), parts: make([][]byte, count)}
		g[id] = v
	}
	if len(v.parts) != count {
		return nil, protocolError
	}
	if v.parts[i] != nil {
		if !bytes.Equal(v.parts[i], f.payload) {
			return nil, protocolError
		}
		return nil, nil
	}
	v.parts[i] = bytes.Clone(f.payload)
	v.total += len(f.payload)
	if v.total > 65536 {
		return nil, protocolError
	}
	for _, p := range v.parts {
		if p == nil {
			return nil, nil
		}
	}
	delete(g, id)
	return bytes.Join(v.parts, nil), nil
}
