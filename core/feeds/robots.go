package feeds

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// robotsCache keeps each site's rules for the life of the Reader (one collection run).
type robotsCache struct {
	mu    sync.Mutex
	rules map[string]*robotRules
}

// robotRules are the Allow/Disallow lines that apply to us; denyAll when robots.txt could not be read.
type robotRules struct {
	allow, disallow []string
	denyAll         bool
}

// allowed checks robots.txt for one page: our own group (« 9itchibot ») first, else « * ».
// A missing robots.txt (404) allows everything; an unreadable one (error, 5xx) allows nothing.
func (r *Reader) allowed(ctx context.Context, u *url.URL) error {
	if r.robots == nil {
		r.robots = &robotsCache{rules: map[string]*robotRules{}}
	}
	site := u.Scheme + "://" + u.Host
	r.robots.mu.Lock()
	rules, ok := r.robots.rules[site]
	r.robots.mu.Unlock()
	if !ok {
		rules = r.fetchRobots(ctx, site)
		r.robots.mu.Lock()
		r.robots.rules[site] = rules
		r.robots.mu.Unlock()
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	if rules.denyAll || !rules.permits(path) {
		return ErrBlocked
	}
	return nil
}

func (r *Reader) fetchRobots(ctx context.Context, site string) *robotRules {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, site+"/robots.txt", nil)
	if err != nil {
		return &robotRules{denyAll: true}
	}
	req.Header.Set("User-Agent", r.UserAgent)
	resp, err := r.HTTP.Do(req)
	if err != nil {
		return &robotRules{denyAll: true}
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode >= 400 && resp.StatusCode < 500:
		return &robotRules{}
	case resp.StatusCode != http.StatusOK:
		return &robotRules{denyAll: true}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil && !errors.Is(err, io.EOF) {
		return &robotRules{denyAll: true}
	}
	return parseRobots(string(body), botName(r.UserAgent))
}

// botName is the first word of the user agent, lower-cased, without its version (« 9itchibot/1.0 (...) » -> « 9itchibot »).
func botName(ua string) string {
	name := strings.ToLower(strings.Fields(ua + " x")[0])
	if i := strings.Index(name, "/"); i > 0 {
		name = name[:i]
	}
	return name
}

// parseRobots keeps the group naming our bot, else the « * » group.
func parseRobots(body, bot string) *robotRules {
	type group struct {
		agents          []string
		allow, disallow []string
	}
	var groups []*group
	var cur *group
	lastWasAgent := false
	for _, line := range strings.Split(body, "\n") {
		if i := strings.Index(line, "#"); i >= 0 {
			line = line[:i]
		}
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key, val = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(val)
		switch key {
		case "user-agent":
			if !lastWasAgent || cur == nil {
				cur = &group{}
				groups = append(groups, cur)
			}
			cur.agents = append(cur.agents, strings.ToLower(val))
			lastWasAgent = true
		case "allow", "disallow":
			lastWasAgent = false
			if cur == nil {
				continue
			}
			if key == "allow" {
				cur.allow = append(cur.allow, val)
			} else if val != "" {
				cur.disallow = append(cur.disallow, val)
			}
		default:
			lastWasAgent = false
		}
	}
	var star, mine *group
	for _, g := range groups {
		for _, a := range g.agents {
			if a == "*" && star == nil {
				star = g
			}
			if a != "*" && strings.Contains(bot, a) && mine == nil {
				mine = g
			}
		}
	}
	g := mine
	if g == nil {
		g = star
	}
	if g == nil {
		return &robotRules{}
	}
	return &robotRules{allow: g.allow, disallow: g.disallow}
}

// permits applies the longest matching rule; Allow wins a tie. « * » matches anything, a final « $ » ends the path.
func (r *robotRules) permits(path string) bool {
	best, allowed := -1, true
	for _, p := range r.disallow {
		if n := matchLen(p, path); n > best {
			best, allowed = n, false
		}
	}
	for _, p := range r.allow {
		if n := matchLen(p, path); n >= best && n >= 0 {
			best, allowed = n, true
		}
	}
	return allowed
}

// matchLen is the pattern's length when it matches the start of path, or -1.
func matchLen(pattern, path string) int {
	if pattern == "" {
		return -1
	}
	anchored := strings.HasSuffix(pattern, "$")
	p := strings.TrimSuffix(pattern, "$")
	parts := strings.Split(p, "*")
	pos := 0
	for i, part := range parts {
		if i == 0 {
			if !strings.HasPrefix(path, part) {
				return -1
			}
			pos = len(part)
			continue
		}
		j := strings.Index(path[pos:], part)
		if j < 0 {
			return -1
		}
		pos += j + len(part)
	}
	if anchored && pos != len(path) && !strings.HasSuffix(p, "*") {
		return -1
	}
	return len(pattern)
}
