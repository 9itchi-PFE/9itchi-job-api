package services

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"9itchi-job-api/models/db"
)

// minPublishDescription is the shortest description, in characters, an offer or a topic is published with without
// an admin.
const minPublishDescription = 80

// Why the automatic publishing leaves an offer pending (jobs.review_note).
const (
	NoteNoTitle     = "titre manquant"
	NoteNoCompany   = "entreprise manquante"
	NoteShortDetail = "description trop courte"
	// NotePartialBook: the book was too long to read whole; its topics wait for an admin.
	NotePartialBook = "livre lu en partie"
)

// publishable says why an offer (collected, or a book topic) cannot go online without an admin; "" when it can: a
// title, a company and a description of at least minPublishDescription characters.
func publishable(job *db.Job) string {
	switch {
	case strings.TrimSpace(job.Title) == "":
		return NoteNoTitle
	case strings.TrimSpace(job.Company) == "":
		return NoteNoCompany
	case utf8.RuneCountInString(strings.TrimSpace(job.Description)) < minPublishDescription:
		return NoteShortDetail
	}
	return ""
}

// sharedOf is what the topics of a book that say something agree on: a value is kept when at least two topics give
// it and no topic gives another. Topics that say nothing do not count.
func sharedOf(topics []*db.BookTopic) db.JobFill {
	type tally struct {
		value string
		n     int
		mixed bool
	}
	add := func(t *tally, v string) {
		switch {
		case v == "":
		case t.n == 0:
			t.value, t.n = v, 1
		case t.value == v:
			t.n++
		default:
			t.mixed = true
		}
	}
	var loc, start, months, mode tally
	for _, t := range topics {
		if t == nil {
			continue
		}
		add(&loc, strings.TrimSpace(t.Location))
		add(&start, dayOrEmpty(t.StartsOn))
		if t.DurationMonths != nil {
			add(&months, strconv.Itoa(*t.DurationMonths))
		}
		if t.WorkMode != nil {
			add(&mode, *t.WorkMode)
		}
	}
	shared := func(t tally) string {
		if t.mixed || t.n < 2 {
			return ""
		}
		return t.value
	}
	out := db.JobFill{Location: shared(loc), WorkMode: shared(mode)}
	if d, err := parseDay(shared(start)); err == nil {
		out.StartsOn = d
	}
	if n, err := strconv.Atoi(shared(months)); err == nil {
		out.DurationMonths = &n
	}
	return out
}

// fillFor keeps of shared what job lacks: a value job has is never replaced.
func fillFor(job *db.Job, shared db.JobFill) db.JobFill {
	var f db.JobFill
	if strings.TrimSpace(job.Location) == "" {
		f.Location = shared.Location
	}
	if job.StartsOn == nil {
		f.StartsOn = shared.StartsOn
	}
	if job.DurationMonths == nil {
		f.DurationMonths = shared.DurationMonths
	}
	if job.WorkMode == nil || *job.WorkMode == "" {
		f.WorkMode = shared.WorkMode
	}
	return f
}

// fillEmpty is true when f adds nothing.
func fillEmpty(f db.JobFill) bool {
	return f.Location == "" && f.StartsOn == nil && f.DurationMonths == nil && f.WorkMode == "" && len(f.Skills) == 0
}
