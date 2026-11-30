package main

import (
	"strconv"
	"strings"
	"unicode"

	"9itchi-job-api/models/api"

	"golang.org/x/text/unicode/norm"
)

// Why a planned PDF matches a book already on the site.
const (
	sameFile    = "même nom de fichier"
	samePDF     = "même PDF (même taille, autre nom)"
	sameCompany = "même entreprise"
)

// siteBooks indexes the books already on the site, so a PDF imported before (or a copy of it under another name)
// is not sent twice.
type siteBooks struct {
	byFile    map[string]api.AdminBookResponse
	bySize    map[int]api.AdminBookResponse
	byCompany map[string]api.AdminBookResponse
}

func indexBooks(books []api.AdminBookResponse) *siteBooks {
	s := &siteBooks{byFile: map[string]api.AdminBookResponse{}, bySize: map[int]api.AdminBookResponse{}, byCompany: map[string]api.AdminBookResponse{}}
	for _, b := range books {
		s.add(b)
	}
	return s
}

func (s *siteBooks) add(b api.AdminBookResponse) {
	if b.FileName != nil && *b.FileName != "" {
		s.byFile[strings.ToLower(*b.FileName)] = b
	}
	if b.FileSize != nil && *b.FileSize > 0 {
		s.bySize[*b.FileSize] = b
	}
	if k := companyMatchKey(b.Company); k != "" {
		s.byCompany[k] = b
	}
}

// find says which book on the site a planned PDF duplicates: same file name first, then the same PDF under
// another name (same size to the byte), then a book of the same company (a company's book of another year is
// possible, so that one is only reported).
func (s *siteBooks) find(row planRow, size int) (api.AdminBookResponse, string, bool) {
	if b, ok := s.byFile[strings.ToLower(row.File)]; ok {
		return b, sameFile, true
	}
	if b, ok := s.bySize[size]; ok && size > 0 {
		return b, samePDF, true
	}
	company := row.Company
	if company == "" {
		company = strings.TrimSuffix(row.File, ".pdf")
	}
	key := companyMatchKey(company)
	if key == "" {
		return api.AdminBookResponse{}, "", false
	}
	if b, ok := s.byCompany[key]; ok {
		return b, sameCompany, true
	}
	// « Orange » on the site and « Orange Tunisie » here, or the other way round: one name is the other's words.
	for k, b := range s.byCompany {
		if containsWords(key, k) || containsWords(k, key) {
			return b, sameCompany, true
		}
	}
	return api.AdminBookResponse{}, "", false
}

// companyMatchKey is a company name in lower case, without accents, letters and digits only
// (« OneTech - Group » and « onetech group » match; « Société Générale » and « Societe Generale » too).
func companyMatchKey(company string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(company)) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.FieldsFunc(b.String(), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
}

// describeBook names a book of the site in a CSV cell: « Orange Tunisie · 2026 · Orange.pdf · published ».
func describeBook(b api.AdminBookResponse) string {
	parts := []string{b.Company}
	if b.Year > 0 {
		parts = append(parts, strconv.Itoa(b.Year))
	}
	if b.FileName != nil && *b.FileName != "" {
		parts = append(parts, *b.FileName)
	}
	parts = append(parts, b.Status)
	return strings.Join(parts, " · ")
}

// containsWords says whether the words of small appear, in order and side by side, among the words of big.
func containsWords(big, small string) bool {
	return small != "" && strings.Contains(" "+big+" ", " "+small+" ")
}
