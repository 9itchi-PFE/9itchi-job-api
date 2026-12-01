package feeds

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// keyRest is how long a key the aggregator refused (401, 402, 403, 429) is left aside.
const keyRest = time.Hour

// keyRing spreads a board kind's calls over its keys: each call starts at the next key (round robin) and a refused
// key rests for keyRest while the others are tried. Shared by every source of the same kind.
type keyRing struct {
	mu      sync.Mutex
	next    int
	resting map[string]time.Time
}

var (
	ringsMu sync.Mutex
	rings   = map[string]*keyRing{}
)

func ringOf(kind string) *keyRing {
	ringsMu.Lock()
	defer ringsMu.Unlock()
	r, ok := rings[kind]
	if !ok {
		r = &keyRing{resting: map[string]time.Time{}}
		rings[kind] = r
	}
	return r
}

// splitKeys reads a comma separated list of keys (spaces and empty entries out, duplicates once).
func splitKeys(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, k := range strings.Split(s, ",") {
		if k = strings.TrimSpace(k); k != "" && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}

// order is the keys to try for one call: from the next key round, resting keys last.
func (r *keyRing) order(keys []string, now time.Time) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	start := r.next % len(keys)
	r.next++
	var ready, rest []string
	for i := range keys {
		k := keys[(start+i)%len(keys)]
		if until, ok := r.resting[k]; ok && now.Before(until) {
			rest = append(rest, k)
		} else {
			ready = append(ready, k)
		}
	}
	return append(ready, rest...)
}

func (r *keyRing) rest(key string, until time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.resting[key] = until
}

// boardKeys are a keyed board's keys: the token an admin set (read on every run, a comma separated list too) when it
// gives a key, else the env keys. Never logged.
type boardKeys struct {
	kind  string
	env   string
	token func() string
}

// set tells whether the board may have a key: env keys, or an admin token to read at run time.
func (k boardKeys) set() bool { return k.token != nil || len(splitKeys(k.env)) > 0 }

// HasKey tells whether a key is there now (env, or the admin token): RunDue skips a keyed board without one instead
// of running it into a refusal and a 24 h pause.
func (k boardKeys) HasKey() bool { return len(k.list()) > 0 }

// list is the keys an admin set and the env keys, pooled (each once), so every key takes its turn.
func (k boardKeys) list() []string {
	token := ""
	if k.token != nil {
		token = k.token()
	}
	return splitKeys(token + "," + k.env)
}

// call runs one paid call with the keys: a refused answer (ErrAuth, ErrRateLimited) rests that key and the next is
// tried, so the source is paused only when every key was refused. It returns the key of the last try (the one the
// call is charged to) and its error; no key at all (the tracker briefly down, say) is ErrNoKey, not a refusal.
func (k boardKeys) call(fn func(key string) error) (string, error) {
	keys := k.list()
	if len(keys) == 0 {
		return "", fmt.Errorf("%s: %w", k.kind, ErrNoKey)
	}
	ring := ringOf(k.kind)
	order := ring.order(keys, time.Now())
	var err error
	for i, key := range order {
		err = fn(key)
		if (!errors.Is(err, ErrAuth) && !errors.Is(err, ErrRateLimited)) || i == len(order)-1 {
			return key, err
		}
		ring.rest(key, time.Now().Add(keyRest))
	}
	return "", err // unreachable: order is never empty
}

// called is the paid calls of a run that failed: one when a key was tried, none when there was no key.
func called(key string) int {
	if key == "" {
		return 0
	}
	return 1
}
