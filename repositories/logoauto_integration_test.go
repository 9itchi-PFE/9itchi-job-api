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

func TestLogoQueueAndBackoff(t *testing.T) {
	store := newTestStore(t)
	auto, logos := NewLogoAutoRepository(store), NewLogoRepository(store)
	ctx := context.Background()

	_, err := logos.Set(ctx, "safran", "Safran", []byte("png"), "")
	require.NoError(t, err)
	require.NoError(t, auto.Enqueue(ctx, map[string]string{"acme": "Acme", "safran": "Safran", "zeta": "Zeta"}))
	require.NoError(t, auto.Enqueue(ctx, nil))

	now := time.Now()
	due, err := auto.Due(ctx, now.Add(time.Second), 10)
	require.NoError(t, err)
	require.Len(t, due, 2, "a company that has a logo is not queued")
	assert.Equal(t, []string{"acme", "zeta"}, []string{due[0].CompanyKey, due[1].CompanyKey})
	assert.Equal(t, 0, due[0].Tries)

	n, err := auto.Tries(ctx, "acme")
	require.NoError(t, err)
	assert.Equal(t, 0, n)
	require.NoError(t, auto.Missed(ctx, "acme", "Acme", 1, now.Add(24*time.Hour), "site"))
	n, err = auto.Tries(ctx, "acme")
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	n, err = auto.Tries(ctx, "unknown")
	require.NoError(t, err)
	assert.Equal(t, 0, n)

	// Queued again by a new offer: it keeps its turn.
	require.NoError(t, auto.Enqueue(ctx, map[string]string{"acme": "Acme"}))
	due, err = auto.Due(ctx, now.Add(time.Second), 10)
	require.NoError(t, err)
	require.Len(t, due, 1)
	assert.Equal(t, "zeta", due[0].CompanyKey)
	due, err = auto.Due(ctx, now.Add(25*time.Hour), 1)
	require.NoError(t, err)
	require.Len(t, due, 1, "limit")
	assert.Equal(t, "zeta", due[0].CompanyKey, "oldest turn first")

	// A company that got a logo meanwhile is not due.
	_, err = auto.SetAuto(ctx, "zeta", "Zeta", []byte("png"), "icon_service")
	require.NoError(t, err)
	due, err = auto.Due(ctx, now.Add(25*time.Hour), 10)
	require.NoError(t, err)
	require.Len(t, due, 1)
	assert.Equal(t, "acme", due[0].CompanyKey)

	require.NoError(t, auto.Done(ctx, "acme"))
	due, err = auto.Due(ctx, now.Add(25*time.Hour), 10)
	require.NoError(t, err)
	assert.Empty(t, due)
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
