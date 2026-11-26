package services

import (
	"regexp"
	"time"

	"9itchi-job-api/core/feeds"
	"9itchi-job-api/models/db"
)

const (
	// maxBoardExtract bounds the board offers sent to ai-api in one run (boards return many offers).
	maxBoardExtract = 20
	// maxBoardAge: a board offer posted longer ago is left out.
	maxBoardAge = 30 * 24 * time.Hour
)

var (
	// boardInternRe spots an internship in a board offer's title or job type.
	boardInternRe = regexp.MustCompile(`(?i)\b(stages?|stagiaires?|internships?|interns?|pfe|alternance|alternants?|apprenti(s|e|es|ssage)?|graduates?|trainees?|fin d['’ ]?[ée]tudes?)\b`)
	// seniorRe spots a title that is not for a student.
	seniorRe = regexp.MustCompile(`(?i)\b(senior|lead|principal|manager)\b|\d+\+\s*(years|ans)\b`)
)

// keep tells whether a board offer may be a PFE before anything is stored or sent to ai-api, and why not.
func keep(p feeds.Posting, src *db.Source, now time.Time) (bool, string) {
	switch {
	case p.URL == "":
		return false, "no link"
	case !boardInternRe.MatchString(p.Title) && !boardInternRe.MatchString(p.Contract):
		return false, "not an internship"
	case seniorRe.MatchString(p.Title):
		return false, "senior"
	case !feeds.InPlaces(src.Places)(p.Location) && (!p.Remote || !feeds.InPlaces(src.Places)("remote")):
		return false, "place"
	case p.PostedAt != nil && now.Sub(*p.PostedAt) > maxBoardAge:
		return false, "too old"
	}
	return true, ""
}
