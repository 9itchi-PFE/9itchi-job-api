package mapping

import (
	"time"

	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"
)

func ToJobResponse(j *db.Job) *api.JobResponse {
	return &api.JobResponse{
		ID:             j.ID,
		Title:          j.Title,
		Company:        j.Company,
		Location:       j.Location,
		ContractType:   j.ContractType,
		SourceURL:      j.SourceURL,
		Source:         j.Source,
		Description:    j.Description,
		PostedAt:       j.PostedAt,
		StipendTND:     j.StipendTND,
		DurationMonths: j.DurationMonths,
		WorkMode:       j.WorkMode,
		StartsOn:       day(j.StartsOn),
		ClosesOn:       day(j.ClosesOn),
		Skills:         skills(j.Skills),
		PairOK:         j.PairOK,
		BookID:         j.BookID,
		EasyApply:      j.ApplyEmail != nil,
		CreatedAt:      j.CreatedAt,
		UpdatedAt:      j.UpdatedAt,
	}
}

func ToJobSummaryResponse(j *db.JobSummary) api.JobSummaryResponse {
	return api.JobSummaryResponse{
		ID:             j.ID,
		Title:          j.Title,
		Company:        j.Company,
		Location:       j.Location,
		ContractType:   j.ContractType,
		SourceURL:      j.SourceURL,
		Source:         j.Source,
		Snippet:        j.Snippet,
		PostedAt:       j.PostedAt,
		StipendTND:     j.StipendTND,
		DurationMonths: j.DurationMonths,
		WorkMode:       j.WorkMode,
		ClosesOn:       day(j.ClosesOn),
		Skills:         skills(j.Skills),
		PairOK:         j.PairOK,
		BookID:         j.BookID,
		EasyApply:      j.EasyApply,
	}
}

// day formats a date column as YYYY-MM-DD (nil stays nil).
func day(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format("2006-01-02")
	return &s
}

// skills never returns null in JSON.
func skills(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
