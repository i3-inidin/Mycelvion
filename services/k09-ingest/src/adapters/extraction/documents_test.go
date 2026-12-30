// Documents for the tests, as small as their format allows.

package extraction_test

import (
	"archive/zip"
	"bytes"
	"fmt"
	"strings"
	"testing"
)

const (
	word = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"

	// mail has an attachment.
	mail = "From: a@example.org\r\nTo: b@example.org\r\nSubject: Trains\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=x\r\n\r\n" +
		"--x\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nThe ticket is attached.\r\n" +
		"--x\r\nContent-Type: text/plain; charset=utf-8\r\n" +
		"Content-Disposition: attachment; filename=\"ticket.txt\"\r\n\r\nSeat 12 in coach 7.\r\n--x--\r\n"
)

// The files of a Word document besides its text.
const (
	types = `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="xml" ContentType="application/xml"/>` +
		`<Override PartName="/word/document.xml" ContentType="` + word + `.main+xml"/>` +
		`<Override PartName="/word/styles.xml" ` +
		`ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/></Types>`
	relation = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		`<Relationship Id="rId1" Target="%s" ` +
		`Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/%s"/></Relationships>`
	namespace = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"`
	styles    = `<w:styles ` + namespace + `><w:style w:type="paragraph" w:styleId="Heading1">` +
		`<w:name w:val="heading 1"/></w:style></w:styles>`
	content = `<w:document ` + namespace + `><w:body>` +
		`<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>%s</w:t></w:r></w:p>` +
		`<w:p><w:r><w:t>%s</w:t></w:r></w:p></w:body></w:document>`
)

// docx returns a Word document with a heading and a paragraph.
func docx(t *testing.T, heading, paragraph string) []byte {
	t.Helper()
	var file bytes.Buffer
	archive := zip.NewWriter(&file)
	for _, each := range [][2]string{
		{"[Content_Types].xml", types},
		{"_rels/.rels", fmt.Sprintf(relation, "word/document.xml", "officeDocument")},
		{"word/_rels/document.xml.rels", fmt.Sprintf(relation, "styles.xml", "styles")},
		{"word/styles.xml", styles},
		{"word/document.xml", fmt.Sprintf(content, heading, paragraph)},
	} {
		entry, err := archive.Create(each[0])
		if err == nil {
			_, err = entry.Write([]byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + each[1]))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return file.Bytes()
}

// pdf returns a PDF document with a page for each text.
func pdf(pages ...string) []byte {
	var kids []string
	for index := range pages {
		kids = append(kids, fmt.Sprintf("%d 0 R", 4+2*index))
	}
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages)),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	for index, text := range pages {
		drawn := fmt.Sprintf("BT /F1 12 Tf 72 720 Td (%s) Tj ET", text)
		objects = append(objects,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents %d 0 R "+
				"/Resources << /Font << /F1 3 0 R >> >> >>", 5+2*index),
			fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(drawn), drawn))
	}
	var file, table bytes.Buffer
	file.WriteString("%PDF-1.4\n")
	for index, object := range objects {
		fmt.Fprintf(&table, "%010d 00000 n \n", file.Len())
		fmt.Fprintf(&file, "%d 0 obj\n%s\nendobj\n", index+1, object)
	}
	start := file.Len()
	fmt.Fprintf(&file, "xref\n0 %d\n0000000000 65535 f \n%s", len(objects)+1, table.String())
	fmt.Fprintf(&file, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, start)
	return file.Bytes()
}
