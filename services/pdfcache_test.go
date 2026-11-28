package services

import (
	"context"
	"testing"
	"time"

	"9itchi-job-api/models/db"
	"9itchi-job-api/services/mocks"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPDFCacheKeepsTheLatestFilesWithinItsSize(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	c := newPDFCache(func() time.Time { return now })
	big := make([]byte, pdfCacheBytes/2)
	c.put("a", &db.BookFile{Data: big})
	now = now.Add(time.Minute)
	c.put("b", &db.BookFile{Data: big})
	now = now.Add(time.Minute)
	require.NotNil(t, c.get("a"), "a is read again: b is now the oldest")
	now = now.Add(time.Minute)
	c.put("c", &db.BookFile{Data: make([]byte, 10)})
	assert.Nil(t, c.get("b"), "the least recently read file makes room")
	assert.NotNil(t, c.get("a"))
	assert.NotNil(t, c.get("c"))

	now = now.Add(pdfCacheTTL + time.Second)
	assert.Nil(t, c.get("c"), "a file unread for too long is let go")

	c.put("huge", &db.BookFile{Data: make([]byte, pdfCacheBytes+1)})
	assert.Nil(t, c.get("huge"), "a file larger than the cache is not kept")
}

func TestTheBookPDFIsReadFromTheDatabaseOnceThenFromMemory(t *testing.T) {
	reads := 0
	books := &mocks.BookRepository{GetFileFn: func(context.Context, string) (*db.BookFile, error) {
		reads++
		return &db.BookFile{BookID: "x", Data: []byte("%PDF")}, nil
	}}
	svc := NewBookAdminService(books, &mocks.JobRepository{}, nil, "", nil, nil, nil)
	const id = "11111111-1111-4111-8111-111111111111"
	for range 3 {
		f, apiErr := svc.File(context.Background(), id, false)
		require.Nil(t, apiErr)
		assert.Equal(t, []byte("%PDF"), f.Data)
	}
	assert.Equal(t, 1, reads)
}
