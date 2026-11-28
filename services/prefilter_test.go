package services

import (
	"testing"
	"time"

	"9itchi-job-api/core/feeds"
	"9itchi-job-api/models/db"

	"github.com/stretchr/testify/assert"
)

func TestKeep(t *testing.T) {
	src := &db.Source{Places: []string{"tunisia", "tunis", "remote", "worldwide", "anywhere"}}
	recent, old := fixedNow.Add(-29*24*time.Hour), fixedNow.Add(-31*24*time.Hour)
	for _, tc := range []struct {
		p      feeds.Posting
		want   bool
		reason string
	}{
		{feeds.Posting{Title: "Stage PFE Développement Web", URL: "u", Location: "Tunis"}, true, ""},
		{feeds.Posting{Title: "Software Engineering Intern", URL: "u", Location: "Remote"}, true, ""},
		{feeds.Posting{Title: "Data Analyst", Contract: "Internship", URL: "u"}, true, ""},
		{feeds.Posting{Title: "Alternance DevOps", URL: "u", Location: "Worldwide"}, true, ""},
		{feeds.Posting{Title: "Graduate Trainee", URL: "u", Location: "Paris", Remote: true}, true, ""},
		{feeds.Posting{Title: "Projet de fin d'études IA", URL: "u", PostedAt: &recent}, true, ""},
		{feeds.Posting{Title: "Stage PFE", Location: "Tunis"}, false, "no link"},
		{feeds.Posting{Title: "Backend Developer", URL: "u", Contract: "Full-time"}, true, ""},
		{feeds.Posting{Title: "Senior Ingénieur Logiciel", URL: "u"}, true, ""},
		{feeds.Posting{Title: "Sales Manager", URL: "u", Contract: "Full-time"}, false, "not an internship, alternance or engineering job"},
		{feeds.Posting{Title: "Stage data", URL: "u", Location: "Paris"}, false, "place"},
		{feeds.Posting{Title: "Stage data", URL: "u", PostedAt: &old}, false, "too old"},
	} {
		ok, reason := keep(tc.p, src, fixedNow)
		assert.Equal(t, tc.want, ok, tc.p.Title)
		assert.Equal(t, tc.reason, reason, tc.p.Title)
	}
}

func TestContractOf(t *testing.T) {
	for text, want := range map[string]string{
		"Alternance DevOps":           "contract",
		"Apprenti développeur":        "contract",
		"Stage PFE Data":              "internship",
		"Software Engineering Intern": "internship",
		"Ingénieur logiciel CDI":      "full_time",
		"Backend Developer":           "full_time",
	} {
		assert.Equal(t, want, contractOf(text), text)
	}
}
