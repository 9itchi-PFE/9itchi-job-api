package core

import (
	"testing"

	"9itchi-job-api/internal/testpdf"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPDFPages(t *testing.T) {
	pages, err := PDFPages(testpdf.Build("PFE Book 2027\nNovapay Systems", "", "Sujet NP-01 (mobile)\nKotlin, Room"), 500)
	require.NoError(t, err)
	require.Len(t, pages, 3)
	assert.Equal(t, "PFE Book 2027\nNovapay Systems", pages[0])
	assert.Equal(t, "", pages[1], "a page without text stays in its place: the page numbers hold")
	assert.Equal(t, "Sujet NP-01 (mobile)\nKotlin, Room", pages[2])

	_, err = PDFPages(testpdf.Build("a", "b", "c"), 2)
	assert.ErrorIs(t, err, ErrTooManyPages)
	for name, data := range map[string][]byte{"empty": nil, "not a pdf": []byte("PK\x03\x04 a docx"), "garbage": []byte("%PDF-1.4 garbage"),
		"cut": testpdf.Build("a")[:60]} {
		_, err = PDFPages(data, 500)
		assert.ErrorIs(t, err, ErrUnreadablePDF, name)
	}
}

func TestPDFFirstPages(t *testing.T) {
	pages, err := PDFFirstPages(testpdf.Build("a", "b", "c", "d"), 2)
	require.NoError(t, err)
	assert.Len(t, pages, 2, "only the first pages, however many there are")
	pages, err = PDFFirstPages(testpdf.Build("a"), 5)
	require.NoError(t, err)
	assert.Len(t, pages, 1)
	_, err = PDFFirstPages([]byte("not a pdf"), 5)
	assert.ErrorIs(t, err, ErrUnreadablePDF)
}
