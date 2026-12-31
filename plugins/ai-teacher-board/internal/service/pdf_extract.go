package service

import (
	"bytes"
	"strings"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"
)

// pdfExtraction is the text read from a PDF, page by page. The library keeps
// the pages so the reader can open one, and the joined text feeds search,
// digests and lesson prompts the same way a text upload does.
type pdfExtraction struct {
	Pages      []string
	Text       string
	PageCount  int
	EmptyPages int
	Truncated  bool
	Readable   bool
}

const (
	pdfMaxPages = 400 // a 400-page book is already far beyond a course
	pdfMaxChars = 1_500_000
)

// extractPDFText reads the text layer of a PDF in pure Go. It mirrors what
// the original aha-tutor does with pdf.js: the model is only asked to look at
// pictures when a page has no text of its own (a scan), never to read text
// that the file already carries.
func extractPDFText(data []byte) (pdfExtraction, error) {
	result := pdfExtraction{}
	reader, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return result, err
	}
	total := reader.NumPage()
	if total <= 0 {
		return result, nil
	}
	result.PageCount = total
	pages := make([]string, 0, total)
	fonts := map[string]*pdf.Font{}
	var joined strings.Builder
	charBudget := pdfMaxChars
	for number := 1; number <= total && number <= pdfMaxPages; number++ {
		page := reader.Page(number)
		for _, name := range page.Fonts() {
			if _, ok := fonts[name]; !ok {
				font := page.Font(name)
				fonts[name] = &font
			}
		}
		text, pageErr := page.GetPlainText(fonts)
		if pageErr != nil {
			// One broken page must not throw away the book around it.
			text = ""
		}
		text = normalizePDFText(text)
		if text == "" {
			result.EmptyPages++
		}
		pages = append(pages, text)
		if charBudget > 0 && text != "" {
			runes := []rune(text)
			if len(runes) > charBudget {
				runes = runes[:charBudget]
				result.Truncated = true
			}
			charBudget -= len(runes)
			if joined.Len() > 0 {
				joined.WriteString("\n\n")
			}
			joined.WriteString(string(runes))
		}
	}
	if total > pdfMaxPages {
		result.Truncated = true
	}
	result.Pages = pages
	result.Text = strings.TrimSpace(joined.String())
	result.Readable = result.Text != ""
	return result, nil
}

// normalizePDFText keeps the line structure a PDF text layer carries, drops
// control characters a broken content stream can leave behind, and turns runs
// of blank lines into one paragraph break.
func normalizePDFText(value string) string {
	if !utf8.ValidString(value) {
		value = strings.ToValidUTF8(value, "")
	}
	value = strings.ReplaceAll(value, "\r\n", "\n")
	value = strings.ReplaceAll(value, "\r", "\n")
	lines := strings.Split(value, "\n")
	out := make([]string, 0, len(lines))
	blanks := 0
	for _, line := range lines {
		line = strings.Map(func(r rune) rune {
			if r == '\t' {
				return ' '
			}
			if r < 0x20 || r == 0x7f {
				return -1
			}
			return r
		}, line)
		line = strings.TrimSpace(line)
		if line == "" {
			blanks++
			continue
		}
		if len(out) > 0 && blanks > 0 {
			out = append(out, "")
		}
		blanks = 0
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
