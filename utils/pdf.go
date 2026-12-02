package utils

import (
	"bytes"
	"fmt"
	"strings"
)

// BuildSimpleSummaryPDF menghasilkan dokumen PDF 1.4 ringkas berukuran A4 (595x842)
// menggunakan font standar Helvetica untuk kebutuhan unduh per-entry jurnal (F7.2).
func BuildSimpleSummaryPDF(title string, sections []string) []byte {
	var wrapped []string
	for _, s := range sections {
		for _, line := range strings.Split(s, "\n") {
			wrapped = append(wrapped, wrapPDFLine(line, 82)...)
		}
	}

	var content strings.Builder
	content.WriteString("BT\n")
	content.WriteString("/F2 15 Tf\n")
	content.WriteString("50 790 Td\n")
	content.WriteString(fmt.Sprintf("(%s) Tj\n", escapePDFString(sanitizePDFASCII(title))))
	content.WriteString("/F1 10 Tf\n")
	content.WriteString("0 -24 Td\n")
	content.WriteString("14 TL\n")

	y := 766
	for _, line := range wrapped {
		if y < 60 {
			break
		}
		content.WriteString(fmt.Sprintf("(%s) Tj T*\n", escapePDFString(sanitizePDFASCII(line))))
		y -= 14
	}
	content.WriteString("ET\n")

	streamData := content.String()

	objects := []string{
		"1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n",
		"2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n",
		"3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents 4 0 R /Resources << /Font << /F1 5 0 R /F2 6 0 R >> >> >>\nendobj\n",
		fmt.Sprintf("4 0 obj\n<< /Length %d >>\nstream\n%sendstream\nendobj\n", len(streamData), streamData),
		"5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n",
		"6 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold >>\nendobj\n",
	}

	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")

	offsets := make([]int, len(objects)+1)
	for i, obj := range objects {
		offsets[i+1] = pdf.Len()
		pdf.WriteString(obj)
	}

	xrefOffset := pdf.Len()
	pdf.WriteString(fmt.Sprintf("xref\n0 %d\n", len(objects)+1))
	pdf.WriteString("0000000000 65535 f \n")
	for i := 1; i <= len(objects); i++ {
		pdf.WriteString(fmt.Sprintf("%010d 00000 n \n", offsets[i]))
	}

	pdf.WriteString(fmt.Sprintf("trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xrefOffset))
	return pdf.Bytes()
}

func wrapPDFLine(s string, maxLen int) []string {
	s = strings.TrimRight(s, "\r")
	if len(s) <= maxLen {
		return []string{s}
	}
	var out []string
	words := strings.Fields(s)
	if len(words) == 0 {
		return []string{""}
	}
	var curr strings.Builder
	for _, w := range words {
		if curr.Len() == 0 {
			curr.WriteString(w)
			continue
		}
		if curr.Len()+1+len(w) <= maxLen {
			curr.WriteByte(' ')
			curr.WriteString(w)
		} else {
			out = append(out, curr.String())
			curr.Reset()
			curr.WriteString(w)
		}
	}
	if curr.Len() > 0 {
		out = append(out, curr.String())
	}
	return out
}

func escapePDFString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "(", `\(`)
	s = strings.ReplaceAll(s, ")", `\)`)
	return s
}

func sanitizePDFASCII(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 32 && r <= 126 {
			b.WriteRune(r)
		} else if r == '\t' {
			b.WriteByte(' ')
		} else {
			b.WriteByte(' ')
		}
	}
	return b.String()
}
