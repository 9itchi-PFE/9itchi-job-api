package core

import (
	"testing"

	"9itchi-job-api/internal/testpdf"

	"github.com/ledongthuc/pdf"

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

func TestPDFPagesWithoutMutool(t *testing.T) {
	saved := mutoolPath
	mutoolPath = ""
	t.Cleanup(func() { mutoolPath = saved })
	pages, err := PDFPages(testpdf.Build("PFE Book 2027\nNovapay Systems", "", "Sujet NP-01 (mobile)\nKotlin, Room"), 500)
	require.NoError(t, err)
	assert.Equal(t, []string{"PFE Book 2027\nNovapay Systems", "", "Sujet NP-01 (mobile)\nKotlin, Room"}, pages)
}

func TestPDFPagesMutoolFails(t *testing.T) {
	saved := mutoolPath
	mutoolPath = "/nonexistent/mutool"
	t.Cleanup(func() { mutoolPath = saved })
	pages, err := PDFPages(testpdf.Build("a b", "c"), 500)
	require.NoError(t, err)
	assert.Equal(t, []string{"a b", "c"}, pages, "the Go reader takes over")
}

func TestRowText(t *testing.T) {
	pieces := func(s ...string) pdf.TextHorizontal {
		out := pdf.TextHorizontal{}
		for _, x := range s {
			out = append(out, pdf.Text{S: x})
		}
		return out
	}
	cases := map[string]struct {
		in   pdf.TextHorizontal
		want string
	}{
		"words":                           {pieces("Sujet", "NP-01", "(mobile)"), "Sujet NP-01 (mobile)"},
		"glyphs with their own spaces":    {pieces("P", "", "F", "", "E", "", " ", "", "B", "", "O", "", "O", "", "K"), "PFE BOOK"},
		"empty piece ends a block":        {pieces("V", "O", "U", "S", " ", "C", "", "P", "o", "u", "r"), "VOUS C Pour"},
		"spaced-out word without spaces":  {pieces("W", "W", "W", ".", "D", "E", "V"), "WWW.DEV"},
		"few single letters stay words":   {pieces("Option", "A", "ou", "B"), "Option A ou B"},
		"runs of spaces become one space": {pieces("a", " ", " ", " ", "b"), "a b"},
		"nothing":                         {pieces(), ""},
	}
	for name, c := range cases {
		assert.Equal(t, c.want, rowText(c.in), name)
	}
}

func TestTidy(t *testing.T) {
	assert.Equal(t, "LES SIX SUJETS\nUn sujet par profil.", tidy("  LES  SIX SUJETS \n\n\t\nUn   sujet par profil.\n"))
}

func TestTidyLetterSpaced(t *testing.T) {
	assert.Equal(t, "PFE BOOK 2026–2027\n0 2 • OPPORTUNITÉS\nOption A ou B", tidy("P F E  B O O K  2 0 2 6 – 2 0 2 7\n0 2   •   O P P O R T U N I T É S\nOption A ou B"))
}
