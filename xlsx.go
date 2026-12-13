//go:build !console

package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

// Ek chhoti si .xlsx file, bina kisi bahari library ke.
// Excel, LibreOffice aur Google Sheets teeno ise khol lete hain.

type xlsxBook struct {
	Company   string
	Period    string
	Title     string
	Rows      []searchRow
	Count     int
	Total     float64
	Generated string
}

func xmlEsc(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")
	return r.Replace(s)
}

func colName(i int) string {
	// 0 -> A, 25 -> Z, 26 -> AA
	s := ""
	for i >= 0 {
		s = string(rune('A'+i%26)) + s
		i = i/26 - 1
	}
	return s
}

func buildXLSX(b xlsxBook) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	add := func(name, body string) error {
		f, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = f.Write([]byte(body))
		return err
	}

	contentTypes := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
<Default Extension="xml" ContentType="application/xml"/>
<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>
<Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>
<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>
</Types>`

	rels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>
</Relationships>`

	workbook := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
<sheets><sheet name="Vouchers" sheetId="1" r:id="rId1"/></sheets>
</workbook>`

	workbookRels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>
</Relationships>`

	// styles: 0 normal, 1 bold, 2 number 1,234.00, 3 bold + bottom line
	styles := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
<numFmts count="1"><numFmt numFmtId="164" formatCode="#,##0.00"/></numFmts>
<fonts count="3">
<font><sz val="11"/><name val="Calibri"/></font>
<font><b/><sz val="11"/><name val="Calibri"/></font>
<font><b/><sz val="14"/><name val="Calibri"/></font>
</fonts>
<fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills>
<borders count="2">
<border><left/><right/><top/><bottom/><diagonal/></border>
<border><left/><right/><top/><bottom style="thin"><color rgb="FF9AA7B4"/></bottom><diagonal/></border>
</borders>
<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>
<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>
<cellXfs count="4">
<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>
<xf numFmtId="0" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1"/>
<xf numFmtId="164" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>
<xf numFmtId="0" fontId="2" fillId="0" borderId="0" xfId="0" applyFont="1"/>
</cellXfs>
</styleSheet>`

	var sh bytes.Buffer
	sh.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
<cols>
<col min="1" max="1" width="13" customWidth="1"/>
<col min="2" max="2" width="18" customWidth="1"/>
<col min="3" max="3" width="11" customWidth="1"/>
<col min="4" max="4" width="34" customWidth="1"/>
<col min="5" max="5" width="15" customWidth="1"/>
<col min="6" max="6" width="15" customWidth="1"/>
</cols>
<sheetData>`)

	rowNum := 0
	writeRow := func(cells []string, style int, numCell string, numStyle int) {
		rowNum++
		sh.WriteString(fmt.Sprintf(`<row r="%d">`, rowNum))
		for i, c := range cells {
			ref := colName(i) + strconv.Itoa(rowNum)
			sh.WriteString(fmt.Sprintf(`<c r="%s" t="inlineStr" s="%d"><is><t xml:space="preserve">%s</t></is></c>`, ref, style, xmlEsc(c)))
		}
		if numCell != "" {
			ref := colName(len(cells)) + strconv.Itoa(rowNum)
			sh.WriteString(fmt.Sprintf(`<c r="%s" s="%d"><v>%s</v></c>`, ref, numStyle, numCell))
		}
		sh.WriteString(`</row>`)
	}

	// Title block
	writeRow([]string{"Munshiji - vouchers"}, 3, "", 0)
	if b.Company != "" {
		writeRow([]string{"Company", b.Company}, 0, "", 0)
	}
	if b.Period != "" {
		writeRow([]string{"Period", b.Period}, 0, "", 0)
	}
	writeRow([]string{"What this is", b.Title}, 0, "", 0)
	writeRow([]string{"Made", b.Generated}, 0, "", 0)
	writeRow([]string{"Vouchers", strconv.Itoa(b.Count), "Total"}, 1, fmtAmount(b.Total), 2)
	rowNum++ // blank row
	writeRow([]string{"Date", "Voucher type", "Number", "Party", "Amount", "Money in / out"}, 1, "", 0)

	for _, r := range b.Rows {
		rowNum++
		dir := "neither in nor out"
		switch r.Bucket {
		case "sales", "bank_receipt":
			dir = "money in"
		case "purchase", "payment":
			dir = "money out"
		}
		sh.WriteString(fmt.Sprintf(`<row r="%d">`, rowNum))
		sh.WriteString(fmt.Sprintf(`<c r="A%d" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, rowNum, xmlEsc(r.Date)))
		sh.WriteString(fmt.Sprintf(`<c r="B%d" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, rowNum, xmlEsc(r.Type)))
		sh.WriteString(fmt.Sprintf(`<c r="C%d" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, rowNum, xmlEsc(r.No)))
		sh.WriteString(fmt.Sprintf(`<c r="D%d" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, rowNum, xmlEsc(r.Party)))
		sh.WriteString(fmt.Sprintf(`<c r="E%d" s="2"><v>%s</v></c>`, rowNum, fmtAmount(r.Amount)))
		sh.WriteString(fmt.Sprintf(`<c r="F%d" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, rowNum, xmlEsc(dir)))
		sh.WriteString(`</row>`)
	}
	sh.WriteString(`</sheetData></worksheet>`)

	for _, part := range []struct{ name, body string }{
		{"[Content_Types].xml", contentTypes},
		{"_rels/.rels", rels},
		{"xl/workbook.xml", workbook},
		{"xl/_rels/workbook.xml.rels", workbookRels},
		{"xl/styles.xml", styles},
		{"xl/worksheets/sheet1.xml", sh.String()},
	} {
		if err := add(part.name, part.body); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func fmtAmount(f float64) string {
	return strconv.FormatFloat(f, 'f', 2, 64)
}
