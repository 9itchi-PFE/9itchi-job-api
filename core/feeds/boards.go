package feeds

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// Board kinds: job boards and aggregators, read by query (« stage », « PFE »...) rather than by company.
const (
	Tanitjobs      = "tanitjobs"
	Keejob         = "keejob"
	RemoteOK       = "remoteok"
	Remotive       = "remotive"
	Himalayas      = "himalayas"
	Jobicy         = "jobicy"
	Arbeitnow      = "arbeitnow"
	LandingJobs    = "landingjobs"
	WeWorkRemotely = "weworkremotely"
	Adzuna         = "adzuna"
	JSearch        = "jsearch"
	TheirStack     = "theirstack"
	Careerjet      = "careerjet"
)

// BoardKinds lists every board kind a source can have.
var BoardKinds = []string{Tanitjobs, Keejob, RemoteOK, Remotive, Himalayas, Jobicy, Arbeitnow, LandingJobs, WeWorkRemotely, Adzuna,
	JSearch, TheirStack, Careerjet}

// IsBoard tells whether a source kind is a board.
func IsBoard(kind string) bool { return slices.Contains(BoardKinds, kind) }

// BoardResult is one run of a board: the postings read, the cursor to start from next time (0 starts over) and the
// paid API calls made (counted against the source's monthly cap) with the key they went to (never logged).
type BoardResult struct {
	Postings []Posting
	Next     int
	Calls    int
	Key      string
}

// Board reads one page of a job board or aggregator, from cursor (a page, or a query x country index).
type Board interface {
	Fetch(ctx context.Context, cursor int) (BoardResult, error)
}

// BoardConfig is what a board needs: its key and account id (keyed aggregators), and the queries and countries searched.
// Key may be a comma separated list; Token, when set, gives the keys an admin set (read on every run, they win over Key).
type BoardConfig struct {
	Key, ID   string
	Token     func() string
	Queries   []string
	Countries []string
}

// Boards builds a board by kind. A keyed board returns nil (an untyped nil Board) when it has neither key nor Token: it
// is disabled.
// A new board is one file and one entry here.
var Boards = map[string]func(BoardConfig, *Reader) Board{
	Adzuna:     newAdzuna,
	JSearch:    newJSearch,
	TheirStack: newTheirStack,
	Careerjet:  newCareerjet,
}

// rotation picks the query and country at cursor in queries x countries (both non-empty), and the cursor after it
// (back to 0 after the last pair): one pair per run.
func rotation(queries, countries []string, cursor int) (query, country string, next int) {
	n := len(queries) * len(countries)
	i := cursor % n
	if i < 0 {
		i = 0
	}
	return queries[i/len(countries)], countries[i%len(countries)], (i + 1) % n
}

// supported keeps the countries (lower-cased) a board searches, in order.
func supported(countries []string, ok func(string) bool) []string {
	out := []string{}
	for _, c := range countries {
		if c = strings.ToLower(strings.TrimSpace(c)); ok(c) && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

// BoardSet holds the boards that can run (built from Boards, without the disabled ones).
type BoardSet struct {
	boards  map[string]Board
	builds  map[string]func(BoardConfig, *Reader) Board
	configs map[string]BoardConfig
	reader  *Reader
}

// NewBoardSet builds every board of Boards with its config (by kind); boards returning nil are left out.
func NewBoardSet(configs map[string]BoardConfig, r *Reader) *BoardSet {
	set := &BoardSet{boards: map[string]Board{}, builds: map[string]func(BoardConfig, *Reader) Board{}, configs: configs, reader: r}
	for kind, build := range Boards {
		if b := build(configs[kind], r); b != nil {
			set.boards[kind] = b
			set.builds[kind] = build
		}
	}
	return set
}

// Enabled tells whether a board of this kind can run.
// A keyed board counts only while it has a key (an admin may add or remove one at any time).
func (s *BoardSet) Enabled(kind string) bool {
	b, ok := s.boards[kind]
	if k, keyed := b.(interface{ HasKey() bool }); ok && keyed {
		return k.HasKey()
	}
	return ok
}

// Fetch reads one page of the board of this kind. extra queries (the students' terms) are searched after the
// configured ones, by the boards that search by query; the board is rebuilt for this run with them.
func (s *BoardSet) Fetch(ctx context.Context, kind string, cursor int, extra []string) (BoardResult, error) {
	b, ok := s.boards[kind]
	if !ok {
		return BoardResult{}, fmt.Errorf("board %q is not configured", kind)
	}
	if len(extra) > 0 {
		cfg := s.configs[kind]
		cfg.Queries = mergeQueries(cfg.Queries, extra)
		if nb := s.builds[kind](cfg, s.reader); nb != nil {
			b = nb
		}
	}
	return b.Fetch(ctx, cursor)
}

// mergeQueries appends the extra queries not already in base (case-insensitive), base first.
func mergeQueries(base, extra []string) []string {
	out := slices.Clone(base)
	for _, q := range extra {
		if q = strings.TrimSpace(q); q != "" && !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, q) }) {
			out = append(out, q)
		}
	}
	return out
}
