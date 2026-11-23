package mapping

import (
	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"
)

func ToJobResponse(j *db.Job) *api.JobResponse {
	return &api.JobResponse{
		ID:           j.ID,
		Title:        j.Title,
		Company:      j.Company,
		Location:     j.Location,
		ContractType: j.ContractType,
		SourceURL:    j.SourceURL,
		Source:       j.Source,
		Description:  j.Description,
		PostedAt:     j.PostedAt,
		CreatedAt:    j.CreatedAt,
		UpdatedAt:    j.UpdatedAt,
	}
}

func ToJobSummaryResponse(j *db.JobSummary) api.JobSummaryResponse {
	return api.JobSummaryResponse{
		ID:           j.ID,
		Title:        j.Title,
		Company:      j.Company,
		Location:     j.Location,
		ContractType: j.ContractType,
		SourceURL:    j.SourceURL,
		Source:       j.Source,
		Snippet:      j.Snippet,
		PostedAt:     j.PostedAt,
	}
}
