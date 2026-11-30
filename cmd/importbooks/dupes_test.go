package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"9itchi-job-api/models/api"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func book(id, company, file string, size int) api.AdminBookResponse {
	b := api.AdminBookResponse{Status: "published"}
	b.ID, b.Company, b.Year = id, company, 2027
	if file != "" {
		b.FileName = &file
	}
	if size > 0 {
		b.FileSize = &size
	}
	return b
}

func TestSiteBooksFind(t *testing.T) {
	site := indexBooks([]api.AdminBookResponse{
		book("1", "Orange", "orange-book.pdf", 1000),
		book("2", "OneTech Group", "", 0),
		book("3", "Société Générale", "SG.pdf", 2000),
	})
	cases := []struct {
		name string
		row  planRow
		size int
		id   string
		why  string
	}{
		{"same file name, any case", planRow{File: "ORANGE-book.pdf", Company: "X"}, 5, "1", sameFile},
		{"same pdf renamed", planRow{File: "autre.pdf", Company: "X"}, 2000, "3", samePDF},
		{"company with more words here", planRow{File: "Orange Tunisie.pdf", Company: "Orange Tunisie"}, 5, "1", sameCompany},
		{"punctuation and accents", planRow{File: "a.pdf", Company: "OneTech - Group"}, 5, "2", sameCompany},
		{"accents folded", planRow{File: "b.pdf", Company: "Societe Generale"}, 5, "3", sameCompany},
		{"empty company uses the file name", planRow{File: "Orange.pdf"}, 5, "1", sameCompany},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b, why, ok := site.find(c.row, c.size)
			require.True(t, ok)
			assert.Equal(t, c.id, b.ID)
			assert.Equal(t, c.why, why)
		})
	}

	_, _, ok := site.find(planRow{File: "Orangina.pdf", Company: "Orangina"}, 5)
	assert.False(t, ok, "a word prefix is not the same company")
	_, _, ok = site.find(planRow{File: "new.pdf", Company: "New Co"}, 0)
	assert.False(t, ok)
}

func TestReadSkipList(t *testing.T) {
	dir := t.TempDir()
	missing, err := readSkipList(filepath.Join(dir, skipFile))
	require.NoError(t, err)
	assert.Empty(t, missing)

	require.NoError(t, os.WriteFile(filepath.Join(dir, skipFile), []byte(bom+"# déjà importés\nOrange Tunisie.pdf\r\n\n  KPMG \n"), 0o644))
	got, err := readSkipList(filepath.Join(dir, skipFile))
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"orange tunisie.pdf": true, "kpmg.pdf": true}, got)
}

func TestImportAllSameCompany(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Orange Tunisie.pdf"), []byte("%PDF-1.4 new"), 0o644))
	rows := []planRow{{File: "Orange Tunisie.pdf", Import: true, Company: "Orange Tunisie"}}
	run := func(opt runOptions) ([]resultRow, int) {
		sent := 0
		f := &fakeAPI{
			listBooksFn: func() ([]api.AdminBookResponse, error) {
				return []api.AdminBookResponse{book("old", "Orange", "orange.pdf", 99)}, nil
			},
			listLogosFn: func() (map[string]bool, error) { return map[string]bool{}, nil },
			importBookFn: func(string, []byte, string) (*api.AdminBookResponse, error) {
				sent++
				b := book("new", "Orange Tunisie", "Orange Tunisie.pdf", 12)
				b.Status = "draft"
				return &b, nil
			},
		}
		res, err := importAll(dir, rows, f, opt, io.Discard, func(time.Duration) {})
		require.NoError(t, err)
		return res, sent
	}

	res, sent := run(runOptions{Wait: time.Second})
	assert.Equal(t, 0, sent)
	assert.Equal(t, "old", res[0].BookID)
	assert.Contains(t, res[0].Message, "-same-company")

	res, sent = run(runOptions{Wait: time.Second, SameCompany: true})
	assert.Equal(t, 1, sent)
	assert.Equal(t, "new", res[0].BookID)
}
