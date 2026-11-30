package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"9itchi-job-api/internal/testpdf"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompanyFromFile(t *testing.T) {
	cases := map[string]string{
		"PFE Book - 2027 - Rose Blanche Group.pdf": "Rose Blanche Group",
		"Stages-PFE-BOOK-2026-2027-EY.pdf":         "EY",
		"Valeo.pdf":                                "Valeo",
		"MEDIANET PFE BOOK 2027.pdf":               "MEDIANET",
		"PFE BOOK -Tendanz Tunisie - 2027.pdf":     "Tendanz Tunisie",
		"MG Consulting & Formation.pdf":            "MG Consulting & Formation",
		"PFE_Book_IGTS_UIK_v3.pdf":                 "IGTS UIK",
		"PFE BOOK.pdf":                             "PFE BOOK",
	}
	for in, want := range cases {
		assert.Equal(t, want, companyFromFile(in), in)
	}
}

func longText(words ...string) string {
	// One line per repeat: text running off the page is not read (MuPDF leaves it out, as a viewer does).
	return strings.TrimSpace(strings.Repeat(strings.Join(words, " ")+"\n", 20))
}

func TestRunPlanWritesCSV(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Acme.pdf"), testpdf.Build(longText("Sujet PFE chez Acme, postulez sur www.acme.tn ou rh@acme.tn")), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Scan.pdf"), testpdf.Build(""), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, overrideDir), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, overrideDir, "Acme.png"), []byte("png"), 0o644))

	var out bytes.Buffer
	require.NoError(t, runPlan(dir, false, &out))

	rows, err := readPlan(filepath.Join(dir, planFile))
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, "Acme.pdf", rows[0].File)
	assert.True(t, rows[0].Import)
	assert.Equal(t, "Acme", rows[0].Company)
	assert.Equal(t, "acme.tn", rows[0].Domain)
	assert.Equal(t, filepath.Join(overrideDir, "Acme.png"), rows[0].Logo)
	assert.True(t, rows[0].HasText)

	assert.Equal(t, "Scan.pdf", rows[1].File)
	assert.False(t, rows[1].Import)
	assert.Contains(t, rows[1].Note, "OCR")
	assert.Contains(t, out.String(), "1 PDF à importer sur 2")
}

func TestRunPlanEmptyFolder(t *testing.T) {
	err := runPlan(t.TempDir(), false, &bytes.Buffer{})
	assert.ErrorContains(t, err, "aucun PDF")
}

func TestReadPlanAcceptsCommaAndEdits(t *testing.T) {
	dir := t.TempDir()
	csv := "fichier,importer,entreprise,logo\nA.pdf,non,Alpha,\nB.pdf,OUI,,logos/B.png\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, planFile), []byte(bom+csv), 0o644))
	rows, err := readPlan(filepath.Join(dir, planFile))
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.False(t, rows[0].Import)
	assert.True(t, rows[1].Import)
	assert.Equal(t, "", rows[1].Company)
	assert.Equal(t, "logos/B.png", rows[1].Logo)
}

func TestReadPlanErrors(t *testing.T) {
	dir := t.TempDir()
	_, err := readPlan(filepath.Join(dir, planFile))
	assert.ErrorContains(t, err, "importbooks plan")

	require.NoError(t, os.WriteFile(filepath.Join(dir, planFile), []byte("a;b\n1;2\n"), 0o644))
	_, err = readPlan(filepath.Join(dir, planFile))
	assert.ErrorContains(t, err, "fichier")
}
