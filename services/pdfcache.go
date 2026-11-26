package services

import (
	"sync"
	"time"

	"9itchi-job-api/models/db"
)

const (
	// pdfCacheBytes is how much PDF the service keeps in memory (the books opened lately).
	pdfCacheBytes = 120 << 20
	// pdfCacheTTL is how long a PDF may be served from there without being read again; one that is never read stays\n\t// until the cache needs the room.
	pdfCacheTTL = 15 * time.Minute
)

// pdfCache keeps the PDFs read lately, so that a viewer asking for one page after another (byte ranges) does not
// read the whole file from the database each time. A book's PDF never changes; deleting a book drops it.
type pdfCache struct {
	mu    sync.Mutex
	files map[string]pdfEntry
	total int
	now   func() time.Time
}

type pdfEntry struct {
	file *db.BookFile
	used time.Time
}

func newPDFCache(now func() time.Time) *pdfCache {
	return &pdfCache{files: map[string]pdfEntry{}, now: now}
}

func (c *pdfCache) get(id string) *db.BookFile {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.files[id]
	if !ok {
		return nil
	}
	if c.now().Sub(e.used) > pdfCacheTTL {
		c.dropLocked(id)
		return nil
	}
	e.used = c.now()
	c.files[id] = e
	return e.file
}

// put keeps a file, letting go of the least recently read ones until everything fits. A file larger than the
// whole cache is not kept.
func (c *pdfCache) put(id string, f *db.BookFile) {
	if f == nil || len(f.Data) > pdfCacheBytes {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dropLocked(id)
	for c.total+len(f.Data) > pdfCacheBytes {
		oldest, at := "", time.Time{}
		for k, e := range c.files {
			if oldest == "" || e.used.Before(at) {
				oldest, at = k, e.used
			}
		}
		c.dropLocked(oldest)
	}
	c.files[id] = pdfEntry{file: f, used: c.now()}
	c.total += len(f.Data)
}

func (c *pdfCache) drop(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dropLocked(id)
}

func (c *pdfCache) dropLocked(id string) {
	if e, ok := c.files[id]; ok {
		c.total -= len(e.file.Data)
		delete(c.files, id)
	}
}
