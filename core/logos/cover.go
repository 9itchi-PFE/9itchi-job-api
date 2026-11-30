package logos

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

// coverTimeout bounds one render of a book's first page.
const coverTimeout = 30 * time.Second

// Mutool renders the first page of a PDF with the mutool command (package mupdf-tools).
type Mutool struct {
	path string
}

// NewMutool finds mutool on the PATH; nil when it is not installed (the book cover source is then off).
func NewMutool() *Mutool {
	p, err := exec.LookPath("mutool")
	if err != nil {
		return nil
	}
	return &Mutool{path: p}
}

// FirstPage renders page 1 of pdf as a PNG at 110 dpi, in a temporary folder removed afterwards. mutool -w/-h would
// replace -r rather than bound it: the caller checks the size of the image instead.
func (m *Mutool) FirstPage(ctx context.Context, pdf []byte) ([]byte, error) {
	return m.Page(ctx, pdf, 1, 110)
}

// Fit renders one page of pdf (counted from 1) as a PNG that fits in w x h pixels, keeping its shape, whatever the
// page size.
func (m *Mutool) Fit(ctx context.Context, pdf []byte, page, w, h int) ([]byte, error) {
	return m.draw(ctx, pdf, page, "-w", strconv.Itoa(w), "-h", strconv.Itoa(h))
}

// Page renders one page of pdf (counted from 1) as a PNG at dpi dots per inch.
func (m *Mutool) Page(ctx context.Context, pdf []byte, page, dpi int) ([]byte, error) {
	return m.draw(ctx, pdf, page, "-r", strconv.Itoa(dpi))
}

// draw runs mutool draw on one page with the size options given, in a temporary folder removed afterwards.
func (m *Mutool) draw(ctx context.Context, pdf []byte, page int, size ...string) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("mutool is not installed")
	}
	dir, err := os.MkdirTemp("", "itchi-cover-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	in, out := filepath.Join(dir, "book.pdf"), filepath.Join(dir, "page.png")
	if err := os.WriteFile(in, pdf, 0o600); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, coverTimeout)
	defer cancel()
	if msg, err := exec.CommandContext(ctx, m.path, append(append([]string{"draw"}, size...), "-F", "png", "-o", out, in, strconv.Itoa(page))...).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("mutool draw: %w (%.200s)", err, msg)
	}
	return os.ReadFile(out)
}
