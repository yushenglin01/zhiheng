// Package office handles the bounded, text-only parts of intranet reports.
package office

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"path"
	"strings"
	"unicode/utf8"
	"zhiheng/internal/core"
)

const WordNamespace = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
const wordMain = "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"
const MaxUpload = 3 << 20

var invalidDocument = core.Bad("请使用未加密、不带宏的 .docx 文档，最多 3 MiB、正文最多 5 万字")

// Never unpack a user file to disk. Only the main document XML is read.
// Word relationships, links, binaries and embedded objects are never resolved.
func ReadDOCX(data []byte) (string, error) {
	if len(data) == 0 || len(data) > MaxUpload {
		return "", invalidDocument
	}
	z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if e != nil || len(z.File) > 256 {
		return "", invalidDocument
	}
	var main, types []byte
	seen := map[string]bool{}
	for _, part := range z.File {
		name := part.Name
		if seen[name] || part.Flags&1 != 0 || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") || path.Clean(name) != strings.TrimSuffix(name, "/") || strings.HasPrefix(name, "../") || strings.Contains(strings.ToLower(name), "vbaproject") {
			return "", invalidDocument
		}
		seen[name] = true
		if name != "word/document.xml" && name != "[Content_Types].xml" {
			continue
		}
		limit := 4 << 20
		if name == "[Content_Types].xml" {
			limit = 64 << 10
		}
		if part.UncompressedSize64 > uint64(limit) {
			return "", invalidDocument
		}
		rd, e := part.Open()
		if e != nil {
			return "", invalidDocument
		}
		raw, e := io.ReadAll(io.LimitReader(rd, int64(limit+1)))
		rd.Close()
		if e != nil || len(raw) > limit {
			return "", invalidDocument
		}
		if name == "word/document.xml" {
			main = raw
		} else {
			types = raw
		}
	}
	if !bytes.Contains(types, []byte(wordMain)) || bytes.Contains(bytes.ToLower(types), []byte("macroenabled")) || len(main) == 0 {
		return "", invalidDocument
	}
	decoder := xml.NewDecoder(bytes.NewReader(main))
	var result strings.Builder
	var depth, body, text, skip int
	root := false
	for {
		token, e := decoder.Token()
		if errors.Is(e, io.EOF) {
			break
		}
		if e != nil {
			return "", invalidDocument
		}
		switch t := token.(type) {
		case xml.Directive:
			return "", invalidDocument
		case xml.StartElement:
			depth++
			if depth > 100 {
				return "", invalidDocument
			}
			if depth == 1 {
				if root || t.Name.Local != "document" || t.Name.Space != WordNamespace {
					return "", invalidDocument
				}
				root = true
			}
			if t.Name.Space != WordNamespace || skip != 0 {
				continue
			}
			switch t.Name.Local {
			case "body":
				if depth == 2 {
					body = depth
				}
			case "del", "moveFrom", "drawing", "object", "pict", "instrText", "altChunk":
				skip = depth
			case "t":
				if body != 0 {
					text = depth
				}
			case "br", "cr":
				if body != 0 {
					result.WriteByte('\n')
				}
			case "tab":
				if body != 0 {
					result.WriteByte('\t')
				}
			}
		case xml.EndElement:
			if text == depth {
				text = 0
			}
			if skip == depth {
				skip = 0
			}
			if body == depth {
				body = 0
			}
			if t.Name.Space == WordNamespace && t.Name.Local == "p" && body != 0 && skip == 0 {
				result.WriteByte('\n')
			}
			depth--
		case xml.CharData:
			if body != 0 && text != 0 && skip == 0 {
				result.Write(t)
			}
		}
		if result.Len() > 200000 {
			return "", invalidDocument
		}
	}
	out := strings.TrimSpace(result.String())
	if out == "" || depth != 0 || utf8.RuneCountInString(out) > 50000 {
		return "", invalidDocument
	}
	return out, nil
}
