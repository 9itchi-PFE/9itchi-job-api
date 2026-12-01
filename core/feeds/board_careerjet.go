package feeds

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// careerjetLocales maps a country to the Careerjet site searched (locale_code); others are skipped in the rotation.
var careerjetLocales = map[string]string{
	"tn": "fr_TN", "fr": "fr_FR", "be": "fr_BE", "ch": "fr_CH", "ma": "fr_MA", "dz": "fr_DZ", "ca": "en_CA",
	"gb": "en_GB", "uk": "en_GB", "ie": "en_IE", "us": "en_US", "de": "de_DE", "es": "es_ES", "it": "it_IT",
	"nl": "nl_NL",
}

// careerjetUserIP is sent as user_ip: the API wants the visitor's address, a scheduled run has none.
const careerjetUserIP = "127.0.0.1"

// careerjetReferer is sent as Referer: the API wants the page that shows the results (the offers page).
const careerjetReferer = "https://9itchi-pfe.com/jobs"

// careerjet reads the Careerjet API v4 https://search.api.careerjet.net/v4/query (Basic auth, the API key as user
// and no password; the key comes from CAREERJET_API_KEY), one query x country per run, newest first.
type careerjet struct {
	r                  *Reader
	keys               boardKeys
	queries, countries []string
}

func newCareerjet(c BoardConfig, r *Reader) Board {
	env := c.Key
	if env == "" {
		env = c.ID
	}
	keys := boardKeys{kind: Careerjet, env: env, token: c.Token}
	countries := supported(c.Countries, func(s string) bool { _, ok := careerjetLocales[s]; return ok })
	if !keys.set() || len(c.Queries) == 0 || len(countries) == 0 {
		return nil
	}
	return &careerjet{r: r, keys: keys, queries: c.Queries, countries: countries}
}

func (b *careerjet) Fetch(ctx context.Context, cursor int) (BoardResult, error) {
	query, country, next := rotation(b.queries, b.countries, cursor)
	q := url.Values{"keywords": {query}, "locale_code": {careerjetLocales[country]}, "user_ip": {careerjetUserIP},
		"user_agent": {b.r.UserAgent}, "page_size": {"50"}, "sort": {"date"}}
	var res struct {
		Type string `json:"type"`
		Jobs []struct {
			Title       string `json:"title"`
			Company     string `json:"company"`
			Locations   string `json:"locations"`
			URL         string `json:"url"`
			Description string `json:"description"`
			Date        string `json:"date"`
		} `json:"jobs"`
	}
	key, err := b.keys.call(func(key string) error {
		header := http.Header{"Authorization": {"Basic " + base64.StdEncoding.EncodeToString([]byte(key+":"))},
			"Referer": {careerjetReferer + "?" + url.Values{"q": {query}}.Encode()}}
		return b.r.sendJSON(ctx, http.MethodGet, b.r.CareerjetBase+"/v4/query?"+q.Encode(), header, nil, &res)
	})
	if err != nil {
		return BoardResult{Calls: called(key), Key: key}, err
	}
	out := []Posting{}
	if !strings.EqualFold(res.Type, "JOBS") {
		return BoardResult{Postings: out, Next: next, Calls: 1, Key: key}, nil
	}
	for _, j := range res.Jobs {
		out = append(out, Posting{Title: Text(j.Title), Company: j.Company, Location: j.Locations, URL: j.URL,
			Text: Text(j.Description), PostedAt: careerjetDate(j.Date), Source: "Careerjet"})
	}
	return BoardResult{Postings: out, Next: next, Calls: 1, Key: key}, nil
}

// careerjetDate reads "Wed, 15 Nov 2025 19:13:43 GMT" (the docs also show it without the space after the comma).
func careerjetDate(s string) *time.Time {
	s = strings.Join(strings.Fields(strings.Replace(s, ",", ", ", 1)), " ")
	if t, err := time.Parse(time.RFC1123, s); err == nil {
		t = t.UTC()
		return &t
	}
	return parseTime(s)
}

// HasKey tells whether the board has a key now (BoardSet.Enabled).
func (b *careerjet) HasKey() bool { return b.keys.HasKey() }
