package services

import (
	"strings"
	"testing"
	"time"

	"9itchi-job-api/models/db"

	"github.com/stretchr/testify/assert"
)

func TestPublishable(t *testing.T) {
	long := strings.Repeat("é", minPublishDescription)
	cases := []struct {
		name string
		job  db.Job
		want string
	}{
		{"complete", db.Job{Title: "Stage PFE", Company: "Novapay", Description: long}, ""},
		{"no title", db.Job{Title: "  ", Company: "Novapay", Description: long}, NoteNoTitle},
		{"no company", db.Job{Title: "Stage PFE", Company: "", Description: long}, NoteNoCompany},
		{"79 characters, counted as runes", db.Job{Title: "Stage PFE", Company: "Novapay", Description: long[:len(long)-len("é")]}, NoteShortDetail},
		{"spaces do not count", db.Job{Title: "Stage PFE", Company: "Novapay", Description: "  " + strings.Repeat("x", 79) + "   "}, NoteShortDetail},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, publishable(&c.job), c.name)
	}
}

func TestSharedOf(t *testing.T) {
	day := func(s string) *time.Time { d, _ := time.Parse("2006-01-02", s); return &d }
	mode := func(s string) *string { return &s }
	topics := []*db.BookTopic{
		{Location: "Sfax", StartsOn: day("2027-02-01"), DurationMonths: intp(6), WorkMode: mode("on_site")},
		{Location: "Sfax", StartsOn: day("2027-02-01"), DurationMonths: intp(4)},
		{Location: "", WorkMode: mode("on_site")},
		nil,
	}
	got := sharedOf(topics)
	assert.Equal(t, "Sfax", got.Location, "topics saying nothing do not break agreement")
	assert.Equal(t, day("2027-02-01"), got.StartsOn)
	assert.Nil(t, got.DurationMonths, "6 and 4 differ: nothing shared")
	assert.Equal(t, "on_site", got.WorkMode)

	one := sharedOf([]*db.BookTopic{{Location: "Tunis"}, {}})
	assert.Equal(t, "", one.Location, "one topic alone is not a shared value")
	assert.True(t, fillEmpty(sharedOf(nil)))
}

func TestFillForNeverOverwrites(t *testing.T) {
	start, _ := time.Parse("2006-01-02", "2027-03-01")
	shared := db.JobFill{Location: "Sfax", StartsOn: &start, DurationMonths: intp(6), WorkMode: "hybrid"}
	mode := "remote"
	own, _ := time.Parse("2006-01-02", "2027-01-15")
	full := &db.Job{Location: "Tunis", StartsOn: &own, DurationMonths: intp(4), WorkMode: &mode}
	assert.True(t, fillEmpty(fillFor(full, shared)), "every value the topic has is kept")

	empty := &db.Job{Location: " "}
	assert.Equal(t, shared, fillFor(empty, shared))

	assert.True(t, fillEmpty(fillFor(&db.Job{}, db.JobFill{})), "nothing shared: nothing added")
}
