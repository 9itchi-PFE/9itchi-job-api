//go:build integration

package repositories

import (
	"context"
	"testing"
	"time"

	"9itchi-job-api/models/db"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSearchCompanies(t *testing.T) {
	repo := NewJobRepository(newTestStore(t))
	ctx := context.Background()
	today := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	t0 := time.Now().Add(-72 * time.Hour).UTC()
	yesterday := today.AddDate(0, 0, -1)
	email := "rh@vermeg.com"

	older := job("Stage Data", "Vermeg", "Tunis, Tunisie", "internship", "Analyse de données avec Python", t0)
	older.ApplyEmail = &email
	newer := job("PFE Développeur Python", "VERMEG ", "Sfax, Tunisie", "internship", "Développement d'API en Python et Go", t0.Add(time.Hour))
	other := job("Stage Python", "Acme", "Sousse", "internship", "Scripts", t0.Add(2*time.Hour))
	paris := job("Stage Python", "Paris Co", "Paris, France", "internship", "Python", t0)
	pending := job("Stage Python", "Hidden", "Tunis", "internship", "Python", t0)
	pending.ReviewStatus = db.ReviewPending
	closed := job("Stage Python", "Closed", "Tunis", "internship", "Python", t0)
	closed.ClosesOn = &yesterday
	nomatch := job("Stage Marketing", "Brand", "Tunis", "internship", "Réseaux sociaux", t0)
	for _, j := range []*db.Job{older, newer, other, paris, pending, closed, nomatch} {
		_, _, err := repo.Upsert(ctx, j)
		require.NoError(t, err)
	}

	got, err := repo.SearchCompanies(ctx, db.CompanySearch{Terms: []string{"python", "donnees"}, OpenOn: today, Limit: 10})
	require.NoError(t, err)
	require.Len(t, got, 3, "published, open, matching companies only")
	v := got[0]
	assert.Equal(t, "vermeg", v.CompanyKey, "two terms first (accents folded)")
	assert.Equal(t, "VERMEG ", v.Company, "newest offer's fields")
	assert.Equal(t, "Développement d'API en Python et Go", v.Description)
	assert.Equal(t, "Sfax, Tunisie", v.Location)
	assert.Equal(t, []string{"PFE Développeur Python", "Stage Data"}, v.Titles)
	assert.Equal(t, []string{email}, v.ApplyEmails)
	assert.Len(t, v.URLs, 2)
	assert.Equal(t, "acme", got[1].CompanyKey, "then newest")
	assert.Empty(t, got[1].ApplyEmails)
	assert.Equal(t, "paris co", got[2].CompanyKey)

	assert.Equal(t, len([]rune(accented)), len([]rune(plain)), "fold tables aligned")
	var folded string
	require.NoError(t, repo.(*jobRepository).store.Conn(ctx).QueryRow(ctx, `SELECT translate(lower($1), $2, $3)`, "DONNÉES Gabès Œ", accented, plain).Scan(&folded))
	assert.Equal(t, "donnees gabes œ", folded)

	got, err = repo.SearchCompanies(ctx, db.CompanySearch{Terms: []string{"python"}, LocationWords: []string{"tunis", "sousse"}, OpenOn: today, Limit: 10})
	require.NoError(t, err)
	keys := []string{}
	for _, c := range got {
		keys = append(keys, c.CompanyKey)
	}
	assert.ElementsMatch(t, []string{"vermeg", "acme"}, keys, "location filter")

	got, err = repo.SearchCompanies(ctx, db.CompanySearch{Terms: []string{"api en python"}, OpenOn: today, Limit: 1})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "vermeg", got[0].CompanyKey, "phrase")

	got, err = repo.SearchCompanies(ctx, db.CompanySearch{Terms: []string{"rust"}, OpenOn: today, Limit: 10})
	require.NoError(t, err)
	assert.Empty(t, got)
}
