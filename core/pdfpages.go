package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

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
	n := 0
	if err == nil {
		n = r.NumPage()
	}
	if n < 1 {
		// MuPDF opens some files the Go library refuses.
		return mutoolOnly(data, maxPages, first)
	}
	if first > 0 {
		n = min(n, first)
	} else if n > maxPages {
		return nil, ErrTooManyPages
	}
	pages, ok := mutoolPages(data, n)
	if !ok {
		pages = make([]string, n)
	}
	for i := 1; i <= n; i++ {
		// A page mutool found empty (or every page, without mutool) is read by the Go library: mutool leaves out
		// text drawn outside the page.
		if pages[i-1] == "" {
			pages[i-1] = pageText(r.Page(i))
		}
	}
	return pages, nil
}

// mutoolOnly reads a PDF the Go library cannot open with mutool alone, under the same page rules.
func mutoolOnly(data []byte, maxPages, first int) ([]string, error) {
	texts, ok := mutoolPages(data, 0)
	switch {
	case !ok || len(texts) == 0:
		return nil, ErrUnreadablePDF
	case first > 0:
		return texts[:min(len(texts), first)], nil
	case len(texts) > maxPages:
		return nil, ErrTooManyPages
	}
	return texts, nil
}

// mutoolPath is the mutool command (package mupdf-tools, in the service image), "" when it is not installed.
// MuPDF reads what the Go library cannot: fonts without a Unicode map (the library then returns « ^B9dp2k »),
// glyphs drawn one by one, columns. Without it, the Go library is used.
var mutoolPath = func() string {
	p, err := exec.LookPath("mutool")
	if err != nil {
		return ""
	}
	return p
}()

// mutoolTimeout bounds the reading of one PDF by mutool.
const mutoolTimeout = 60 * time.Second

// mutoolPages reads the text of the first n pages (all of them when n is 0) with mutool, one text file per page;
// false when mutool is not installed or fails, so the caller reads the PDF itself.
func mutoolPages(data []byte, n int) ([]string, bool) {
	if mutoolPath == "" {
		return nil, false
	}
	dir, err := os.MkdirTemp("", "itchi-text-")
	if err != nil {
		return nil, false
	}
	defer os.RemoveAll(dir)
	in := filepath.Join(dir, "book.pdf")
	if err := os.WriteFile(in, data, 0o600); err != nil {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), mutoolTimeout)
	defer cancel()
	args := []string{"draw", "-q", "-F", "txt", "-o", filepath.Join(dir, "p%d.txt"), in}
	if n > 0 {
		args = append(args, fmt.Sprintf("1-%d", n))
	}
	if err := exec.CommandContext(ctx, mutoolPath, args...).Run(); err != nil {
		return nil, false
	}
	if n == 0 {
		files, _ := filepath.Glob(filepath.Join(dir, "p*.txt"))
		n = len(files)
	}
	pages := make([]string, n)
	for i := range n {
		b, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("p%d.txt", i+1)))
		if err != nil {
			return nil, false
		}
		pages[i] = tidy(string(b))
	}
	return pages, true
}

// wordGap is two spaces or more: between the words of a letter-spaced line (« P F E  B O O K »).
var wordGap = regexp.MustCompile(`[ \t]{2,}`)

// tidy trims each line, drops empty lines, joins letter-spaced words (« P F E  B O O K » -> « PFE BOOK ») and turns
// runs of spaces into one.
func tidy(text string) string {
	var lines []string
	for _, l := range strings.Split(text, "\n") {
		parts := wordGap.Split(strings.TrimSpace(l), -1)
		for i, p := range parts {
			if glyphs := strings.Split(p, " "); len(glyphs) >= 3 && allSingle(glyphs) {
				parts[i] = strings.Join(glyphs, "")
			}
		}
		if l = strings.Join(strings.Fields(strings.Join(parts, " ")), " "); l != "" {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, "\n")
}

func allSingle(glyphs []string) bool {
	for _, g := range glyphs {
		if utf8.RuneCountInString(g) != 1 {
			return false
		}
	}
	return true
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
		sb.WriteString(rowText(row.Content))
		sb.WriteByte('\n')
	}
	return strings.TrimSpace(sb.String())
}

// rowText joins the pieces of text of one row. Many PDFs draw their text glyph by glyph (letter-spaced titles,
// Canva and FlowCV exports): a space after every piece turns « PFE BOOK » into « P F E   B O O K », which the AI
// cannot read. So:
//   - a row that carries its own space glyphs is joined as it is; an empty piece there marks the end of a block of
//     text, read as a space, unless empty pieces sit between most glyphs (then they mean nothing);
//   - a row without space glyphs made mostly of single letters is one spaced-out word, joined without spaces;
//   - any other row is a list of words, joined with spaces.
func rowText(pieces pdf.TextHorizontal) string {
	ownSpaces, empty, single, filled := false, 0, 0, 0
	for _, w := range pieces {
		switch {
		case w.S == "":
			empty++
			continue
		case strings.TrimSpace(w.S) == "":
			ownSpaces = true
		case utf8.RuneCountInString(w.S) == 1:
			single++
		}
		filled++
	}
	sep := " "
	if ownSpaces || (filled >= 4 && single*10 >= filled*8) {
		sep = ""
	}
	emptyIsSpace := ownSpaces && empty*3 < filled
	var sb strings.Builder
	for _, w := range pieces {
		if w.S == "" {
			if emptyIsSpace {
				sb.WriteByte(' ')
			}
			continue
		}
		if sb.Len() > 0 {
			sb.WriteString(sep)
		}
		sb.WriteString(w.S)
	}
	return strings.Join(strings.Fields(sb.String()), " ")
}
