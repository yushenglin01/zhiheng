package office

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"golang.org/x/net/html"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
	"zhiheng/internal/core"
	"zhiheng/internal/genmedia"
)

var invalidFile = core.Bad("文件为空、超限、格式不符或含不支持的内容")

type FilePreview struct {
	MIME string `json:"mime"`
	Text string `json:"text"`
}

func Inspect(name string, data []byte) (FilePreview, error) {
	var p FilePreview
	if len(data) == 0 || len(data) > MaxUpload || !core.Text(name, 150) || name != path.Base(name) || strings.ContainsAny(name, "\\:") || strings.HasPrefix(name, ".") {
		return p, invalidFile
	}
	ext := strings.ToLower(path.Ext(name))
	mime := http.DetectContentType(data)
	switch ext {
	case ".jpg", ".jpeg", ".png":
		c, format, e := image.DecodeConfig(bytes.NewReader(data))
		if e != nil || c.Width <= 0 || c.Height <= 0 || c.Width > 8192 || c.Height > 8192 || int64(c.Width)*int64(c.Height) > 16000000 || (format == "png") != (ext == ".png") {
			return p, invalidFile
		}
		p.MIME = "image/" + format
	case ".pdf":
		if !bytes.HasPrefix(data, []byte("%PDF-")) || !bytes.Contains(data[max(0, len(data)-1024):], []byte("%%EOF")) {
			return p, invalidFile
		}
		p.MIME = "application/pdf"
	case ".ogg", ".opus":
		if !genmedia.Opus(data) {
			return p, invalidFile
		}
		p.MIME = "audio/ogg"
	case ".wav":
		if len(data) < 44 || !bytes.Equal(data[:4], []byte("RIFF")) || string(data[8:12]) != "WAVE" {
			return p, invalidFile
		}
		p.MIME = "audio/wav"
	case ".mp3":
		if mime != "audio/mpeg" && (len(data) < 4 || data[0] != 255 || data[1]&224 != 224) {
			return p, invalidFile
		}
		p.MIME = "audio/mpeg"
	case ".mp4":
		if mime != "video/mp4" {
			return p, invalidFile
		}
		p.MIME = mime
	case ".docx", ".pptx", ".xlsx", ".txt", ".md", ".csv", ".json", ".html", ".htm", ".log":
		p.MIME = "text/plain"
		var err error
		switch ext {
		case ".docx":
			p.Text, err = ReadDOCX(data)
		case ".pptx", ".xlsx":
			p.Text, err = readParts(data, ext == ".pptx")
		case ".html", ".htm":
			p.Text, err = visibleHTML(data)
		default:
			p.Text = strings.TrimPrefix(string(data), "\uFEFF")
		}
		if err != nil {
			return p, err
		}
		if strings.TrimSpace(p.Text) == "" || !utf8.ValidString(p.Text) || strings.ContainsRune(p.Text, 0) || utf8.RuneCountInString(p.Text) > 16000 {
			return p, core.Bad("请提供 UTF-8 文本或有效的办公文件，正文最多 16000 字")
		}
	default:
		return p, invalidFile
	}
	return p, nil
}
func visibleHTML(data []byte) (string, error) {
	if !utf8.Valid(data) {
		return "", invalidFile
	}
	z := html.NewTokenizer(bytes.NewReader(data))
	z.SetMaxBuf(1 << 17)
	var b strings.Builder
	skip := ""
	for {
		token := z.Next()
		if token == html.ErrorToken {
			if z.Err() != io.EOF {
				return "", invalidFile
			}
			break
		}
		if token == html.StartTagToken {
			name, _ := z.TagName()
			if skip == "" && slices.Contains([]string{"script", "style", "iframe", "noscript", "template", "head", "svg", "object"}, string(name)) {
				skip = string(name)
			}
		} else if token == html.EndTagToken {
			n, _ := z.TagName()
			if string(n) == skip {
				skip = ""
			}
		} else if token == html.TextToken && skip == "" {
			if text := strings.TrimSpace(string(z.Text())); text != "" {
				b.WriteString(text)
				b.WriteByte('\n')
			}
		}
		if b.Len() > 96000 {
			return "", invalidFile
		}
	}
	return strings.TrimSpace(b.String()), nil
}

var sheets = regexp.MustCompile("^xl/worksheets/sheet([0-9]{1,5})[.]xml$")
var slides = regexp.MustCompile("^ppt/slides/slide([0-9]{1,5})[.]xml$")

func readParts(data []byte, ppt bool) (string, error) {
	z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if e != nil || len(z.File) > 500 {
		return "", invalidFile
	}
	rule := sheets
	if ppt {
		rule = slides
	}
	type part struct {
		index int
		data  []byte
	}
	parts := []part{}
	seen := map[string]bool{}
	budget := int64(8 << 20)
	for _, f := range z.File {
		n := f.Name
		if f.Flags&1 != 0 || strings.HasPrefix(n, "/") || strings.Contains(n, "\\") || strings.Contains(n, "..") || strings.Contains(strings.ToLower(n), "vbaproject") || seen[n] {
			return "", invalidFile
		}
		seen[n] = true
		match := rule.FindStringSubmatch(n)
		idx := -1
		if len(match) > 0 {
			idx, _ = strconv.Atoi(match[1])
			if idx == 0 {
				return "", invalidFile
			}
		} else if !ppt && n == "xl/sharedStrings.xml" {
			idx = 0
		} else {
			continue
		}
		if !f.Mode().IsRegular() || f.UncompressedSize64 > uint64(budget) {
			return "", invalidFile
		}
		rd, e := f.Open()
		if e != nil {
			return "", invalidFile
		}
		raw, e := io.ReadAll(io.LimitReader(rd, budget+1))
		rd.Close()
		budget -= int64(len(raw))
		if e != nil || budget < 0 {
			return "", invalidFile
		}
		parts = append(parts, part{idx, raw})
	}
	if len(parts) == 0 || len(parts) > 101 || !seen["[Content_Types].xml"] {
		return "", invalidFile
	}
	sort.Slice(parts, func(i, j int) bool { return parts[i].index < parts[j].index })
	var out strings.Builder
	shared := []string{}
	for _, piece := range parts {
		if piece.index > 0 {
			fmt.Fprintf(&out, "\n[%s %d]\n", map[bool]string{true: "幻灯片", false: "工作表"}[ppt], piece.index)
		}
		d := xml.NewDecoder(bytes.NewReader(piece.data))
		var stack []string
		var text strings.Builder
		kind := ""
		for {
			tok, e := d.Token()
			if e == io.EOF {
				break
			}
			if e != nil || len(stack) > 80 || out.Len() > 96000 || text.Len() > 96000 || len(shared) > 50000 {
				return "", invalidFile
			}
			switch v := tok.(type) {
			case xml.Directive:
				return "", invalidFile
			case xml.StartElement:
				name := v.Name.Local
				if len(stack) == 0 && (ppt && name != "sld" || !ppt && piece.index > 0 && name != "worksheet" || !ppt && piece.index == 0 && name != "sst") {
					return "", invalidFile
				}
				stack = append(stack, name)
				if name == "c" {
					kind = ""
					for _, a := range v.Attr {
						if a.Name.Local == "t" {
							kind = a.Value
						}
					}
				}
			case xml.CharData:
				if len(stack) == 0 {
					continue
				}
				parent := stack[len(stack)-1]
				if parent == "t" || parent == "v" && !ppt {
					if ppt {
						out.Write(v)
					} else {
						text.Write(v)
					}
				}
			case xml.EndElement:
				if len(stack) == 0 {
					return "", invalidFile
				}
				stack = stack[:len(stack)-1]
				switch v.Name.Local {
				case "si":
					if piece.index == 0 {
						shared = append(shared, text.String())
						text.Reset()
					}
				case "c":
					if !ppt && piece.index > 0 {
						value := text.String()
						if kind == "s" {
							i, e := strconv.Atoi(value)
							if e != nil || i < 0 || i >= len(shared) {
								return "", invalidFile
							}
							value = shared[i]
						}
						out.WriteString(value)
						out.WriteByte('\t')
						text.Reset()
					}
				case "row", "p":
					out.WriteByte('\n')
				}
			}
		}
	}
	return strings.TrimSpace(out.String()), nil
}
