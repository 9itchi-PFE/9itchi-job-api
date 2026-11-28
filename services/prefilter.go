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
	// engineerRe spots an engineering job (any level): the board also shows these, not only internships.
	engineerRe = regexp.MustCompile(`(?i)\b(ing[ée]nieurs?|ing[ée]nieures?|engineers?|engineering|d[ée]veloppeu(r|rs|se|ses)|developers?|devops|sre|data scientists?|full[- ]?stack|back[- ]?end|front[- ]?end|software)\b`)
	// alternanceRe spots a work-study contract (alternance, apprenticeship).
	alternanceRe = regexp.MustCompile(`(?i)\b(alternance|alternants?|apprenti(s|e|es|ssage)?|apprenticeships?|work[- ]study)\b`)
)

// wanted tells whether an offer is for the board: an internship, a work-study contract or an engineering job.
func wanted(text string) bool {
	return boardInternRe.MatchString(text) || internshipRe.MatchString(text) || engineerRe.MatchString(text)
}

// contractOf names the contract of an offer from its title and job type: internship, contract (alternance) or full_time.
func contractOf(text string) string {
	switch {
	case alternanceRe.MatchString(text):
		return "contract"
	case boardInternRe.MatchString(text) || internshipRe.MatchString(text):
		return "internship"
	}
	return "full_time"
}

// keep tells whether a board offer may be shown (internship, alternance or engineering job) before anything is stored
// or sent to ai-api, and why not.
func keep(p feeds.Posting, src *db.Source, now time.Time) (bool, string) {
	switch {
	case p.URL == "":
		return false, "no link"
	case !wanted(p.Title) && !wanted(p.Contract):
		return false, "not an internship, alternance or engineering job"
	case !feeds.InPlaces(src.Places)(p.Location) && (!p.Remote || !feeds.InPlaces(src.Places)("remote")):
		return false, "place"
	case p.PostedAt != nil && now.Sub(*p.PostedAt) > maxBoardAge:
		return false, "too old"
	}
	return true, ""
}
