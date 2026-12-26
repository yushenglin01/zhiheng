package office

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"io"
	"math/big"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"zhiheng/internal/core"
)

// The workbook is only an offline set of expected values. Never evaluate
// formulae, follow external relationships, or put cells into a model message.
const historyBytes = 4 << 20
const historyRows = 501 // up to 500 groups and one total
const historyColumns = 41

var badHistory = core.Bad("请使用有效的 UTF-8 CSV 或无宏的 Excel 工作簿，最多 4 MiB、41 列、500 个分组和一行合计")
var spreadsheetNumber = regexp.MustCompile(`^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d{1,3})?$`)

type HistoryTable struct {
	Sheets   []string   `json:"sheets"`
	Header   []string   `json:"header"`
	Rows     [][]string `json:"rows"`
	Cached   bool       `json:"cached"`
	Date1904 bool       `json:"date1904"`
}

func ReadHistory(name string, b []byte, index, header int) (HistoryTable, error) {
	var t HistoryTable
	if len(b) < 1 || len(b) > historyBytes || header < 1 || header > 20 || index < 0 {
		return t, badHistory
	}
	var raw [][]string
	switch strings.ToLower(path.Ext(name)) {
	case ".csv":
		if index != 0 || !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
			return t, badHistory
		}
		t.Sheets = []string{"CSV"}
		r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(b, []byte{239, 187, 191})))
		r.FieldsPerRecord = -1
		for {
			row, e := r.Read()
			if e == io.EOF {
				break
			}
			if e != nil || len(raw) >= historyRows+header || len(row) > historyColumns {
				return t, badHistory
			}
			raw = append(raw, row)
		}
	case ".xlsx":
		var e error
		raw, e = t.workbook(b, index)
		if e != nil {
			return t, e
		}
	default:
		return t, badHistory
	}
	if len(raw) <= header {
		return t, core.Bad("表头下没有数据，请选择正确的工作表和表头行")
	}
	t.Header = raw[header-1]
	for j, v := range t.Header {
		v = strings.TrimSpace(v)
		if !core.Text(v, 120) {
			return t, core.Bad("表头有空列或过长，请复核表头行")
		}
		t.Header[j] = v
	}
	for _, row := range raw[header:] {
		if len(row) > len(t.Header) || len(t.Rows) >= historyRows {
			return t, badHistory
		}
		values := make([]string, len(t.Header))
		empty := true
		for j, x := range row {
			v := strings.TrimSpace(x)
			if len(v) > 2048 || strings.ContainsRune(v, 0) {
				return t, badHistory
			}
			values[j] = v
			if v != "" {
				empty = false
			}
		}
		if !empty {
			t.Rows = append(t.Rows, values)
		}
	}
	if len(t.Header) == 0 || len(t.Rows) == 0 {
		return t, badHistory
	}
	return t, nil
}

type richString struct {
	Plain string `xml:"t"`
	Runs  []struct {
		Text string `xml:"t"`
	} `xml:"r"`
}

func (s richString) text() string {
	var b strings.Builder
	b.WriteString(s.Plain)
	for _, run := range s.Runs {
		b.WriteString(run.Text)
	}
	return b.String()
}

type historyCell struct {
	Address string     `xml:"r,attr"`
	Style   int        `xml:"s,attr"`
	Type    string     `xml:"t,attr"`
	V       string     `xml:"v"`
	Inline  richString `xml:"is"`
	Formula *string    `xml:"f"`
}
type workbookIndex struct {
	Properties struct {
		Base bool `xml:"date1904,attr"`
	} `xml:"workbookPr"`
	Sheets []struct {
		Name  string `xml:"name,attr"`
		State string `xml:"state,attr"`
		ID    string `xml:"id,attr"`
	} `xml:"sheets>sheet"`
}
type sheetLinks struct {
	Files []struct {
		ID     string `xml:"Id,attr"`
		Target string `xml:"Target,attr"`
		Mode   string `xml:"TargetMode,attr"`
	} `xml:"Relationship"`
}
type workbookStyles struct {
	Formats []struct {
		ID   int    `xml:"numFmtId,attr"`
		Code string `xml:"formatCode,attr"`
	} `xml:"numFmts>numFmt"`
	Cells []struct {
		ID int `xml:"numFmtId,attr"`
	} `xml:"cellXfs>xf"`
}

// Bound the number of XML objects before decoding repeated rows, cells,
// strings or rich text runs into Go slices. Small compressed files may still
// describe very large object graphs. The second pass reads only vetted parts.
func boundedHistoryXML(data []byte) bool {
	d := xml.NewDecoder(bytes.NewReader(data))
	depth, n, roots := 0, 0, 0
	for {
		t, e := d.Token()
		if e == io.EOF {
			return roots == 1 && depth == 0
		}
		if e != nil {
			return false
		}
		switch t.(type) {
		case xml.Directive:
			return false
		case xml.StartElement:
			if depth == 0 {
				roots++
			}
			depth++
			n++
			if depth > 64 || n > 150000 {
				return false
			}
		case xml.EndElement:
			depth--
		}
	}
}

func (s workbookStyles) percentages() map[int]bool {
	codes := map[int]bool{9: true, 10: true}
	for _, v := range s.Formats {
		if strings.Contains(v.Code, "%") && !strings.Contains(v.Code, `\%`) && !strings.Contains(v.Code, `"%"`) {
			codes[v.ID] = true
		}
	}
	result := map[int]bool{}
	for i, x := range s.Cells {
		result[i] = codes[x.ID]
	}
	return result
}

func (t *HistoryTable) workbook(b []byte, index int) ([][]string, error) {
	book, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if e != nil || len(book.File) > 500 {
		return nil, badHistory
	}
	files := map[string]*zip.File{}
	for _, f := range book.File {
		n := f.Name
		if f.Flags&1 != 0 || strings.HasPrefix(n, "/") || strings.Contains(n, "..") || strings.Contains(n, "\\") || strings.Contains(strings.ToLower(n), "vbaproject") || files[n] != nil {
			return nil, badHistory
		}
		files[n] = f
	}
	remaining := int64(10 << 20)
	read := func(name string, dst any) error {
		f := files[name]
		if f == nil || !f.Mode().IsRegular() || f.UncompressedSize64 > uint64(remaining) {
			return badHistory
		}
		stream, e := f.Open()
		if e != nil {
			return badHistory
		}
		defer stream.Close()
		content, e := io.ReadAll(io.LimitReader(stream, remaining+1))
		remaining -= int64(len(content))
		if e != nil || remaining < 0 || !boundedHistoryXML(content) || xml.Unmarshal(content, dst) != nil {
			return badHistory
		}
		return nil
	}
	var idx workbookIndex
	var links sheetLinks
	if read("xl/workbook.xml", &idx) != nil || read("xl/_rels/workbook.xml.rels", &links) != nil {
		return nil, badHistory
	}
	t.Date1904 = idx.Properties.Base
	names := map[string]string{}
	for _, link := range links.Files {
		target := strings.TrimPrefix(link.Target, "/")
		if !strings.HasPrefix(target, "xl/") {
			target = "xl/" + target
		}
		if link.Mode == "" && sheets.MatchString(target) {
			names[link.ID] = target
		}
	}
	part := ""
	for _, sheet := range idx.Sheets {
		if sheet.State != "" && sheet.State != "visible" {
			continue
		}
		if names[sheet.ID] == "" || !core.Text(sheet.Name, 64) || len(t.Sheets) >= 64 {
			return nil, badHistory
		}
		if len(t.Sheets) == index {
			part = names[sheet.ID]
		}
		t.Sheets = append(t.Sheets, sheet.Name)
	}
	if part == "" {
		return nil, core.Bad("找不到所选工作表")
	}
	var shared struct {
		Items []richString `xml:"si"`
	}
	if files["xl/sharedStrings.xml"] != nil && read("xl/sharedStrings.xml", &shared) != nil {
		return nil, badHistory
	}
	var styles workbookStyles
	if files["xl/styles.xml"] != nil && read("xl/styles.xml", &styles) != nil {
		return nil, badHistory
	}
	percent := styles.percentages()
	var sheet struct {
		Rows []struct {
			N     int           `xml:"r,attr"`
			Cells []historyCell `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if read(part, &sheet) != nil {
		return nil, badHistory
	}
	var rows [][]string
	for _, r := range sheet.Rows {
		n := r.N
		if n == 0 {
			n = len(rows) + 1
		}
		if n <= len(rows) || n > historyRows+20 || len(r.Cells) > historyColumns {
			return nil, badHistory
		}
		for len(rows) < n-1 {
			rows = append(rows, nil)
		}
		var values []string
		for _, cell := range r.Cells {
			col := len(values) + 1
			if cell.Address != "" {
				col = 0
				i := 0
				for _, ch := range cell.Address {
					if ch < 'A' || ch > 'Z' {
						break
					}
					i++
					col = col*26 + int(ch-'A') + 1
					if col > historyColumns {
						return nil, badHistory
					}
				}
				if cell.Address[i:] != strconv.Itoa(n) {
					return nil, badHistory
				}
			}
			if col <= len(values) || col > historyColumns {
				return nil, badHistory
			}
			for len(values) < col-1 {
				values = append(values, "")
			}
			v := cell.V
			if cell.Formula != nil {
				if v == "" {
					return nil, core.Bad("存在未保存结果的公式，请先计算并粘贴为值")
				}
				t.Cached = true
			}
			switch cell.Type {
			case "inlineStr":
				v = cell.Inline.text()
			case "s":
				i, err := strconv.Atoi(v)
				if err != nil || i < 0 || i >= len(shared.Items) {
					return nil, badHistory
				}
				v = shared.Items[i].text()
			case "n", "":
				if percent[cell.Style] && v != "" {
					if len(v) > 64 || !spreadsheetNumber.MatchString(v) {
						return nil, badHistory
					}
					pct, ok := new(big.Rat).SetString(v)
					if !ok {
						return nil, badHistory
					}
					v = pct.Mul(pct, big.NewRat(100, 1)).FloatString(8) + "%"
				}
			case "str", "d", "b":
			case "e":
				return nil, core.Bad("工作表中有计算错误，请先修正历史报表")
			default:
				return nil, badHistory
			}
			if len(v) > 2048 {
				return nil, badHistory
			}
			values = append(values, v)
		}
		rows = append(rows, values)
	}
	return rows, nil
}
