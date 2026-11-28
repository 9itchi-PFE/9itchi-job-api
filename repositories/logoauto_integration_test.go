//go:build integration

package repositories

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"9itchi-job-api/models/db"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// nextTry is how far from now a company's next turn is, in hours.
func nextTry(t *testing.T, store *Store, key string) float64 {
	var h float64
	require.NoError(t, store.Conn(context.Background()).QueryRow(context.Background(),
		`SELECT extract(epoch FROM next_try_at - now()) / 3600 FROM logo_attempts WHERE company_key = $1`, key).Scan(&h))
	return h
}

func TestLogoQueueClaimAndBackoff(t *testing.T) {
	store := newTestStore(t)
	auto, logos := NewLogoAutoRepository(store), NewLogoRepository(store)
	ctx := context.Background()

	_, err := logos.Set(ctx, "safran", "Safran", []byte("png"), "")
	require.NoError(t, err)
	require.NoError(t, auto.Enqueue(ctx, map[string]string{"acme": "Acme", "safran": "Safran", "zeta": "Zeta"}))
	require.NoError(t, auto.Enqueue(ctx, nil))

	due, err := auto.Claim(ctx, 1, time.Hour)
	require.NoError(t, err)
	require.Len(t, due, 1, "limit")
	assert.Equal(t, "acme", due[0].CompanyKey, "oldest turn first, then by key")
	assert.InDelta(t, 1, nextTry(t, store, "acme"), 0.05, "claimed: its turn moves an hour later")
	due, err = auto.Claim(ctx, 10, time.Hour)
	require.NoError(t, err)
	require.Len(t, due, 1, "a company that has a logo is not queued; a claimed one is not due")
	assert.Equal(t, "zeta", due[0].CompanyKey)
	due, err = auto.Claim(ctx, 10, time.Hour)
	require.NoError(t, err)
	assert.Empty(t, due)

	// Each miss waits longer: 1 day, 7 days, then 30 days.
	for i, hours := range []float64{24, 7 * 24, 30 * 24, 30 * 24} {
		require.NoError(t, auto.Missed(ctx, "acme", "Acme", "site"))
		assert.InDelta(t, hours, nextTry(t, store, "acme"), 0.05, "miss %d", i+1)
	}
	var tries int
	var last string
	require.NoError(t, store.Conn(ctx).QueryRow(ctx, `SELECT tries, last_source FROM logo_attempts WHERE company_key = 'acme'`).Scan(&tries, &last))
	assert.Equal(t, 4, tries)
	assert.Equal(t, "site", last)
	require.NoError(t, auto.Missed(ctx, "new", "New", ""))
	assert.InDelta(t, 24, nextTry(t, store, "new"), 0.05, "a first miss of a company never queued")

	// Queued again by a new offer: it keeps its turn.
	require.NoError(t, auto.Enqueue(ctx, map[string]string{"acme": "Acme"}))
	assert.InDelta(t, 30*24, nextTry(t, store, "acme"), 0.05)

	// An upload ends the search.
	_, err = logos.Set(ctx, "acme", "Acme", []byte("png"), "")
	require.NoError(t, err)
	var n int
	require.NoError(t, store.Conn(ctx).QueryRow(ctx, `SELECT count(*) FROM logo_attempts WHERE company_key = 'acme'`).Scan(&n))
	assert.Equal(t, 0, n)
	require.NoError(t, auto.Done(ctx, "zeta"))
	require.NoError(t, store.Conn(ctx).QueryRow(ctx, `SELECT count(*) FROM logo_attempts WHERE company_key = 'zeta'`).Scan(&n))
	assert.Equal(t, 0, n)
}

func TestConcurrentClaimsNeverShareACompany(t *testing.T) {
	store := newTestStore(t)
	auto := NewLogoAutoRepository(store)
	ctx := context.Background()
	queue := map[string]string{}
	for i := range 30 {
		k := fmt.Sprintf("c%02d", i)
		queue[k] = k
	}
	require.NoError(t, auto.Enqueue(ctx, queue))

	var wg sync.WaitGroup
	got := make([][]db.LogoAttempt, 4)
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var err error
			got[i], err = auto.Claim(ctx, 10, time.Hour)
			assert.NoError(t, err)
		}()
	}
	wg.Wait()
	seen := map[string]bool{}
	for _, batch := range got {
		for _, a := range batch {
			assert.False(t, seen[a.CompanyKey], "%s taken twice", a.CompanyKey)
			seen[a.CompanyKey] = true
		}
	}
	assert.Len(t, seen, 30)
}


func TestAutoLogoNeverReplacesAnAdminOne(t *testing.T) {
	store := newTestStore(t)
	auto, logos := NewLogoAutoRepository(store), NewLogoRepository(store)
	ctx := context.Background()

	_, err := auto.Source(ctx, "acme")
	assert.ErrorIs(t, err, ErrNotFound)
	_, err = auto.SetAuto(ctx, "acme", "Acme", []byte("cover"), "book_cover")
	require.NoError(t, err)
	_, err = auto.SetAuto(ctx, "acme", "Acme", []byte("site"), "site")
	require.NoError(t, err, "a found logo is replaced by a newer found one")
	src, err := auto.Source(ctx, "acme")
	require.NoError(t, err)
	assert.Equal(t, "site", src)

	_, err = logos.Set(ctx, "acme", "Acme", []byte("admin"), "11111111-1111-4111-8111-111111111111")
	require.NoError(t, err)
	src, err = auto.Source(ctx, "acme")
	require.NoError(t, err)
	assert.Equal(t, "admin", src, "an upload replaces a found logo and is marked admin")

	_, err = auto.SetAuto(ctx, "acme", "Acme", []byte("icon"), "icon_service")
	assert.ErrorIs(t, err, ErrConflict)
	data, err := logos.Get(ctx, "acme")
	require.NoError(t, err)
	assert.Equal(t, []byte("admin"), data)

	_, err = auto.SetAuto(ctx, "bad", "Bad", []byte("x"), "elsewhere")
	assert.Error(t, err, "unknown source")
}

func TestLogoHints(t *testing.T) {
	store := newTestStore(t)
	auto, jobs, books := NewLogoAutoRepository(store), NewJobRepository(store), NewBookRepository(store)
	ctx := context.Background()

	h, err := auto.Hints(ctx, "acme group")
	require.NoError(t, err)
	assert.Empty(t, h.BookID)
	assert.Empty(t, h.Links)

	j := job("Stage", "ACME  Group ", "Tunis", "internship", "d", time.Now())
	j.SourceURL = "https://careers.acme.tn/1"
	j.ApplyEmail = ptrS("rh@acme.tn")
	_, _, err = jobs.Upsert(ctx, j)
	require.NoError(t, err)
	_, _, err = jobs.Upsert(ctx, job("Other", "Zeta", "Tunis", "internship", "d", time.Now()))
	require.NoError(t, err)
	pdf := []byte("%PDF-1.4 the book")
	b, err := books.CreateImported(ctx, &db.Book{Company: "Acme Group", Title: "PFE book 2027", Year: 2027, PublishedOn: time.Now(),
		Status: db.BookImporting}, &db.BookFile{Filename: "acme.pdf", Size: len(pdf), Data: pdf})
	require.NoError(t, err)

	h, err = auto.Hints(ctx, "acme group")
	require.NoError(t, err)
	assert.Equal(t, b.ID, h.BookID)
	assert.Equal(t, []string{"https://careers.acme.tn/1"}, h.Links)
	assert.Equal(t, []string{"rh@acme.tn"}, h.Emails)
}
