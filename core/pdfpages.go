package core

import (
	"bytes"
	"errors"
	"strings"

	"github.com/ledongthuc/pdf"
)

var (
	// ErrUnreadablePDF means the file is not a PDF that can be opened.
	ErrUnreadablePDF = errors.New("unreadable pdf")
	// ErrTooManyPages means the PDF has more pages than a book can have.
	ErrTooManyPages = errors.New("too many pages")
)

// PDFPages returns the text of each page of a PDF, page 1 first; a page without text (a picture, a scan) is "".
func PDFPages(data []byte, maxPages int) (pages []string, err error) {
	return readPages(data, maxPages, 0)
}

// PDFFirstPages returns the text of the first n pages of a PDF at most, however many pages it has.
func PDFFirstPages(data []byte, n int) ([]string, error) {
	return readPages(data, 0, n)
}

// readPages reads every page (ErrTooManyPages past maxPages), or only the first first pages when first > 0.
func readPages(data []byte, maxPages, first int) (pages []string, err error) {
	// The PDF library can panic on malformed files: turn that into an error.
	defer func() {
		if r := recover(); r != nil {
			pages, err = nil, ErrUnreadablePDF
		}
	}()
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		return nil, ErrUnreadablePDF
	}
	r, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, ErrUnreadablePDF
	}
	n := r.NumPage()
	if n < 1 {
		return nil, ErrUnreadablePDF
	}
	if first > 0 {
		n = min(n, first)
	} else if n > maxPages {
		return nil, ErrTooManyPages
	}
	pages = make([]string, n)
	for i := 1; i <= n; i++ {
		pages[i-1] = pageText(r.Page(i))
	}
	return pages, nil
}

// pageText reads one page row by row; a page that cannot be read is empty rather than the end of the book.
func pageText(p pdf.Page) (text string) {
	defer func() {
		if r := recover(); r != nil {
			text = ""
		}
	}()
	if p.V.IsNull() {
		return ""
	}
	rows, err := p.GetTextByRow()
	if err != nil {
		return ""
	}
	var sb strings.Builder
	for _, row := range rows {
		for j, w := range row.Content {
			if j > 0 {
				sb.WriteByte(' ')
			}
			sb.WriteString(w.S)
		}
		sb.WriteByte('\n')
	}
	return strings.TrimSpace(sb.String())
}
