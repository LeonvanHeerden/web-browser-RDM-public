package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
)

// ─── EXCEL WORKBOOKS (.xlsx) ─────────────────────────
//
// A workbook is a zip of XML files, and a small zip can unpack to a lot: 60 KB of zeros become
// 64 MB, and every empty <c/> of a sheet costs far more memory than its five letters. The sheet
// and its shared strings are therefore read token by token, and only what the table keeps is
// kept: 20000 rows, 200 columns and a limited amount of text.

const (
	xlsxMaxToken  = 1 << 20  // one tag or one text; Excel ends a cell at 32767 characters
	xlsxMaxText   = 32 << 20 // the text of the whole table, and of all shared strings
	xlsxMaxCells  = 2_000_000
	xlsxMaxTexts  = 1_000_000 // shared strings
	xlsxMaxCols   = 200
	xlsxMaxSheets = 10_000 // sheets, and relations of the workbook
	xlsxMaxName   = 256    // the name of a sheet (Excel: 31 characters) or of its file
)

// xlsxMaxBytes is what WRM reads of a workbook, unpacked; it is never kept as a whole.
var xlsxMaxBytes = 128 << 20

// xlsxOne: a workbook at the limits keeps a core busy for seconds, so there is one at a time.
var xlsxOne sync.Mutex

var errXLSXTooBig = errors.New("the workbook is too large to import: keep the rows you need in a smaller sheet, or save it as CSV")

func xlsxColumn(ref string) int {
	n := 0
	for i, r := range ref {
		if i == 4 { // XFD is the last column
			return -1
		}
		if r >= 'A' && r <= 'Z' {
			n = n*26 + int(r-'A'+1)
		} else if r >= 'a' && r <= 'z' {
			n = n*26 + int(r-'a'+1)
		} else {
			break
		}
	}
	return n - 1
}

// xlsxReader gives the XML decoder one byte at a time and stops it at the limits.
type xlsxReader struct {
	r     *bufio.Reader
	token int  // bytes left for this token
	left  *int // and for the workbook
}

func (x *xlsxReader) ReadByte() (byte, error) {
	if x.token == 0 || *x.left <= 0 {
		return 0, errXLSXTooBig
	}
	b, err := x.r.ReadByte()
	x.token--
	*x.left--
	return b, err
}

func (x *xlsxReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	b, err := x.ReadByte()
	if err != nil {
		return 0, err
	}
	p[0] = b
	return 1, nil
}

// xlsxScan reads the XML in r. Names come without their namespace prefix. RawToken keeps no
// list of the open elements, so a deep file costs no memory either.
func xlsxScan(r io.Reader, left *int, start func(name string, attrs []xml.Attr) error, text func([]byte) error, end func(name string) error) error {
	in := &xlsxReader{r: bufio.NewReader(r), left: left}
	d := xml.NewDecoder(in)
	open := 0
	for {
		in.token = xlsxMaxToken
		tok, err := d.RawToken()
		if err == io.EOF && open > 0 {
			err = io.ErrUnexpectedEOF
		}
		if err == io.EOF {
			return nil
		}
		if err == nil {
			switch v := tok.(type) {
			case xml.StartElement:
				open++
				err = start(v.Name.Local, v.Attr)
			case xml.CharData:
				err = text(v)
			case xml.EndElement:
				open--
				err = end(v.Name.Local)
			}
		}
		if err != nil {
			return err
		}
	}
}

func xlsxAttr(attrs []xml.Attr, name string) string {
	for _, a := range attrs {
		if a.Name.Local == name && a.Name.Space == "" {
			return a.Value
		}
	}
	return ""
}

// xlsxRichText collects the text of a shared or an inline string: its <t> elements, also those
// of formatted runs, but not the reading aids (<rPh>) of Japanese text.
type xlsxRichText struct {
	sb       strings.Builder
	in, aids bool
}

func (x *xlsxRichText) start(name string) {
	switch name {
	case "rPh":
		x.aids = true
	case "t":
		x.in = !x.aids
	}
}

func (x *xlsxRichText) end(name string) {
	switch name {
	case "rPh":
		x.aids = false
	case "t":
		x.in = false
	}
}

func (x *xlsxRichText) text(b []byte) error {
	if x.in {
		if x.sb.Len()+len(b) > xlsxMaxToken {
			return errXLSXTooBig
		}
		x.sb.Write(b)
	}
	return nil
}

func (x *xlsxRichText) take() string {
	s := x.sb.String()
	*x = xlsxRichText{}
	return s
}

func xlsxSharedStrings(r io.Reader, left *int) ([]string, error) {
	var out []string
	var cur xlsxRichText
	size := 0
	err := xlsxScan(r, left, func(name string, _ []xml.Attr) error {
		cur.start(name)
		return nil
	}, cur.text, func(name string) error {
		cur.end(name)
		if name == "si" {
			s := cur.take()
			if size += len(s); size > xlsxMaxText || len(out) >= xlsxMaxTexts {
				return errXLSXTooBig
			}
			out = append(out, s)
		}
		return nil
	})
	return out, err
}

// xlsxCell is one cell as the sheet says it.
type xlsxCell struct {
	open, value bool
	col         int
	kind        string // the t attribute
	v           strings.Builder
	inline      xlsxRichText
}

func (c *xlsxCell) String(shared []string) string {
	v := c.v.String()
	switch c.kind {
	case "s":
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 0 && n < len(shared) {
			v = shared[n]
		}
	case "inlineStr":
		v = c.inline.take()
	case "b":
		v = map[string]string{"1": "TRUE", "0": "FALSE"}[v]
	case "e":
		v = ""
	case "str": // the text that a formula made, such as 007
	default:
		if f, err := strconv.ParseFloat(v, 64); err == nil && f == float64(int64(f)) && !strings.ContainsAny(v, "eE") {
			v = strconv.FormatInt(int64(f), 10)
		}
	}
	return v
}

// xlsxSheet reads the first maxInventoryRows rows; more says that there are others with values.
func xlsxSheet(r io.Reader, left *int, shared []string) (rows [][]string, more bool, err error) {
	past := false // in a row after them
	var cell xlsxCell
	enough := errors.New("enough rows")
	rowNo, row, next := 0, -1, 0 // elements so far, the current row, the column of a cell without a reference
	cells, size := 0, 0
	err = xlsxScan(r, left, func(name string, attrs []xml.Attr) error {
		switch name {
		case "row":
			row, next = rowNo, 0
			if n, err := strconv.Atoi(xlsxAttr(attrs, "r")); err == nil && n > 0 {
				row = n - 1
			}
			if rowNo++; row >= maxInventoryRows {
				row, past = -1, true
				return nil
			}
			past = false
			for len(rows) <= row {
				rows = append(rows, []string{})
			}
		case "c":
			cell = xlsxCell{open: true, col: next, kind: xlsxAttr(attrs, "t")}
			if ref := xlsxAttr(attrs, "r"); ref != "" {
				cell.col = xlsxColumn(ref)
			}
			next++
		case "v":
			cell.value = cell.open
		default:
			if cell.open {
				cell.inline.start(name)
			}
		}
		return nil
	}, func(b []byte) error {
		if cell.value {
			if cell.v.Len()+len(b) > xlsxMaxToken {
				return errXLSXTooBig
			}
			cell.v.Write(b)
			return nil
		}
		return cell.inline.text(b)
	}, func(name string) error {
		switch name {
		case "v":
			cell.value = false
		case "row":
			row = -1
		case "c":
			if past && cell.open && cell.String(shared) != "" {
				more = true
				return enough
			}
			if !cell.open || row < 0 || cell.col < 0 || cell.col >= xlsxMaxCols {
				cell = xlsxCell{}
				return nil
			}
			v, line := cell.String(shared), rows[row]
			if v == "" { // Excel also writes the cells that only have a border or a colour
				cell = xlsxCell{}
				return nil
			}
			if grow := cell.col + 1 - len(line); grow > 0 {
				cells += grow
				line = append(line, make([]string, grow)...)
			}
			if size += len(v); size > xlsxMaxText || cells > xlsxMaxCells {
				return errXLSXTooBig
			}
			line[cell.col] = v
			rows[row] = line
			cell = xlsxCell{}
		default:
			cell.inline.end(name)
		}
		return nil
	})
	if errors.Is(err, enough) {
		err = nil
	}
	return rows, more, err
}

func parseXLSX(data []byte, want string) (*tableFile, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("not a valid .xlsx file: %v", err)
	}
	xlsxOne.Lock()
	defer xlsxOne.Unlock()
	left := xlsxMaxBytes
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[strings.TrimPrefix(f.Name, "/")] = f
	}
	open := func(name string) (io.ReadCloser, error) {
		if files[name] == nil {
			return nil, fmt.Errorf("%s is missing", name)
		}
		return files[name].Open()
	}
	// elements calls each for the elements of this name; these files can be long too, for example
	// by thousands of defined names.
	elements := func(file, name string, each func(attrs []xml.Attr)) error {
		rc, err := open(file)
		if err != nil {
			return err
		}
		defer rc.Close()
		n := 0
		return xlsxScan(rc, &left, func(at string, attrs []xml.Attr) error {
			if at == name {
				if n++; n > xlsxMaxSheets {
					return errXLSXTooBig
				}
				for i := range attrs {
					attrs[i].Value = strings.Clone(truncateStr(attrs[i].Value, xlsxMaxName))
				}
				each(attrs)
			}
			return nil
		}, func([]byte) error { return nil }, func(string) error { return nil })
	}
	type sheet struct{ Name, RID string }
	var sheets []sheet
	if err := elements("xl/workbook.xml", "sheet", func(attrs []xml.Attr) {
		s := sheet{Name: xlsxAttr(attrs, "name")}
		for _, a := range attrs {
			if a.Name.Local == "id" && a.Name.Space != "" { // r:id
				s.RID = a.Value
			}
		}
		sheets = append(sheets, s)
	}); err != nil {
		return nil, fmt.Errorf("not an Excel workbook: %w", err)
	}
	if len(sheets) == 0 {
		return nil, fmt.Errorf("the workbook has no sheets")
	}
	target := map[string]string{}
	// without the relations the sheets have their usual names
	_ = elements("xl/_rels/workbook.xml.rels", "Relationship", func(attrs []xml.Attr) {
		p := xlsxAttr(attrs, "Target")
		if strings.HasPrefix(p, "/") {
			p = strings.TrimPrefix(p, "/")
		} else {
			p = "xl/" + p
		}
		target[xlsxAttr(attrs, "Id")] = p
	})
	t := &tableFile{}
	idx := 0
	for i, s := range sheets {
		t.Sheets = append(t.Sheets, s.Name)
		if want != "" && s.Name == want {
			idx = i
		}
	}
	t.Sheet = sheets[idx].Name
	sheetPath := target[sheets[idx].RID]
	if sheetPath == "" {
		sheetPath = fmt.Sprintf("xl/worksheets/sheet%d.xml", idx+1)
	}
	var shared []string
	if rc, err := open("xl/sharedStrings.xml"); err == nil {
		shared, err = xlsxSharedStrings(rc, &left)
		rc.Close()
		if err != nil {
			return nil, fmt.Errorf("the texts of the workbook: %w", err)
		}
	}
	rc, err := open(sheetPath)
	if err != nil {
		return nil, fmt.Errorf("sheet %q: %v", t.Sheet, err)
	}
	defer rc.Close()
	if t.rows, t.more, err = xlsxSheet(rc, &left, shared); err != nil {
		return nil, fmt.Errorf("sheet %q: %w", t.Sheet, err)
	}
	return t, nil
}
