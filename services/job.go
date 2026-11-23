package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"
	"9itchi-job-api/models/mapping"
	"9itchi-job-api/repositories"
	"9itchi-job-api/utils"
)

const (
	defaultPageSize  = 20
	defaultExpiryDay = 60
	minExpiryDays    = 7
	maxTitleLen      = 300
	maxCompanyLen    = 200
	maxLocationLen   = 200
	maxURLLen        = 2048
	maxDescLen       = 100000
)

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// contractAliases maps a normalised input (lowercase, spaces/hyphens -> underscore) to a canonical contract type.
var contractAliases = map[string]string{
	"full_time":  "full_time",
	"fulltime":   "full_time",
	"cdi":        "full_time",
	"part_time":  "part_time",
	"parttime":   "part_time",
	"contract":   "contract",
	"contractor": "contract",
	"cdd":        "contract",
	"temporary":  "contract",
	"internship": "internship",
	"intern":     "internship",
	"stage":      "internship",
	"freelance":  "freelance",
	"other":      "other",
}

// NormalizeContractType returns one of full_time|part_time|contract|internship|freelance|other.
func NormalizeContractType(s string) string {
	key := strings.ToLower(strings.TrimSpace(s))
	key = strings.NewReplacer(" ", "_", "-", "_").Replace(key)
	if v, ok := contractAliases[key]; ok {
		return v
	}
	return "other"
}

// JobHash is the dedup key: sha256(lower(trim(title)) | lower(trim(company)) | lower(trim(location))).
func JobHash(title, company, location string) string {
	norm := func(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
	sum := sha256.Sum256([]byte(norm(title) + "|" + norm(company) + "|" + norm(location)))
	return hex.EncodeToString(sum[:])
}

// JobService holds all business logic for job. Handlers stay thin.
type JobService interface {
	// GET /jobs: search with keyword/location/contract/date filters
	ListJobs(ctx context.Context, userID string, q api.ListJobsQuery) (*api.JobListResponse, *models.ApiError)
	// GET /jobs/recommended: AI-matched offers for the profile
	RecommendedJobs(ctx context.Context, userID string) (*api.JobListResponse, *models.ApiError)
	// GET /jobs/:id: job detail
	GetJob(ctx context.Context, userID string, id string) (*api.JobResponse, *models.ApiError)
	// POST /internal/jobs/ingest: bulk upsert from scrapers with dedup
	IngestJobs(ctx context.Context, req api.IngestJobsRequest) (*api.IngestJobsResponse, *models.ApiError)
	// DELETE /internal/jobs/expired: remove expired offers (olderThanDays 0 = default 60, min 7)
	CleanupExpired(ctx context.Context, olderThanDays int) (*api.CleanupExpiredResponse, *models.ApiError)
}

type jobService struct {
	repo repositories.JobRepository
	now  func() time.Time
}

func NewJobService(repo repositories.JobRepository) JobService {
	return &jobService{repo: repo, now: time.Now}
}

func badRequest(format string, a ...any) *models.ApiError {
	return &models.ApiError{Code: 400, Error: fmt.Errorf(format, a...)}
}

func internalError(op string, err error) *models.ApiError {
	utils.Logger.Logger.Errorw(op, "error", err)
	return &models.ApiError{Code: 500, Error: errors.New("internal server error")}
}

func (s *jobService) ListJobs(ctx context.Context, _ string, q api.ListJobsQuery) (*api.JobListResponse, *models.ApiError) {
	page, size := q.Page, q.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = defaultPageSize
	}
	if size > 100 {
		size = 100
	}
	f := db.JobFilter{
		Query:        strings.TrimSpace(q.Q),
		Location:     strings.TrimSpace(q.Location),
		ContractType: q.ContractType,
		Relevance:    q.Sort == "relevance",
		Limit:        size,
		Offset:       (page - 1) * size,
	}
	if f.ContractType != "" && NormalizeContractType(f.ContractType) != f.ContractType {
		return nil, badRequest("invalid contract_type")
	}
	if q.PostedAfter != "" {
		d, err := time.Parse("2006-01-02", q.PostedAfter)
		if err != nil {
			return nil, badRequest("posted_after must be YYYY-MM-DD")
		}
		f.PostedAfter = &d
	}
	rows, total, err := s.repo.Search(ctx, f)
	if err != nil {
		return nil, internalError("search jobs", err)
	}
	items := make([]api.JobSummaryResponse, 0, len(rows))
	for _, r := range rows {
		if r != nil {
			items = append(items, mapping.ToJobSummaryResponse(r))
		}
	}
	return &api.JobListResponse{Items: items, Total: total, Page: page, PageSize: size}, nil
}

func (s *jobService) RecommendedJobs(_ context.Context, _ string) (*api.JobListResponse, *models.ApiError) {
	return nil, models.NotImplemented()
}

func (s *jobService) GetJob(ctx context.Context, _ string, id string) (*api.JobResponse, *models.ApiError) {
	if !uuidRe.MatchString(id) {
		return nil, badRequest("invalid job id")
	}
	j, err := s.repo.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, &models.ApiError{Code: 404, Error: errors.New("job not found")}
		}
		return nil, internalError("get job", err)
	}
	if j == nil {
		return nil, &models.ApiError{Code: 404, Error: errors.New("job not found")}
	}
	return mapping.ToJobResponse(j), nil
}

// validateIngestItem returns the db row for a valid item or the rejection reason.
func (s *jobService) validateIngestItem(source string, it api.IngestJobItem) (*db.Job, string) {
	title := strings.TrimSpace(it.Title)
	company := strings.TrimSpace(it.Company)
	location := strings.TrimSpace(it.Location)
	switch {
	case title == "":
		return nil, "title is required"
	case company == "":
		return nil, "company is required"
	case len(title) > maxTitleLen:
		return nil, "title too long"
	case len(company) > maxCompanyLen:
		return nil, "company too long"
	case len(location) > maxLocationLen:
		return nil, "location too long"
	case len(it.Description) > maxDescLen:
		return nil, "description too long"
	}
	srcURL := strings.TrimSpace(it.SourceURL)
	u, err := url.Parse(srcURL)
	if srcURL == "" || len(srcURL) > maxURLLen || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, "source_url must be a valid http(s) URL"
	}
	now := s.now()
	postedAt := now
	if p := strings.TrimSpace(it.PostedAt); p != "" {
		t, err := time.Parse(time.RFC3339, p)
		if err != nil {
			t, err = time.Parse("2006-01-02", p)
		}
		if err != nil {
			return nil, "posted_at must be RFC3339 or YYYY-MM-DD"
		}
		if t.After(now) {
			t = now
		}
		postedAt = t
	}
	return &db.Job{
		Title:        title,
		Company:      company,
		Location:     location,
		ContractType: NormalizeContractType(it.ContractType),
		SourceURL:    srcURL,
		Source:       source,
		Description:  strings.TrimSpace(it.Description),
		PostedAt:     postedAt.UTC(),
		Hash:         JobHash(title, company, location),
	}, ""
}

func (s *jobService) IngestJobs(ctx context.Context, req api.IngestJobsRequest) (*api.IngestJobsResponse, *models.ApiError) {
	source := strings.TrimSpace(req.Source)
	if source == "" {
		return nil, badRequest("source is required")
	}
	if len(req.Jobs) > 500 {
		return nil, badRequest("max 500 jobs per call")
	}
	res := &api.IngestJobsResponse{Received: len(req.Jobs), Errors: []api.IngestError{}}
	for i, it := range req.Jobs {
		job, reason := s.validateIngestItem(source, it)
		if job == nil {
			res.Rejected++
			res.Errors = append(res.Errors, api.IngestError{Index: i, Reason: reason})
			continue
		}
		inserted, updated, err := s.repo.Upsert(ctx, job)
		if err != nil {
			utils.Logger.Logger.Errorw("upsert job", "index", i, "error", err)
			res.Rejected++
			res.Errors = append(res.Errors, api.IngestError{Index: i, Reason: "storage error"})
			continue
		}
		if inserted {
			res.Inserted++
		} else if updated {
			res.Updated++
		}
	}
	return res, nil
}

func (s *jobService) CleanupExpired(ctx context.Context, olderThanDays int) (*api.CleanupExpiredResponse, *models.ApiError) {
	if olderThanDays == 0 {
		olderThanDays = defaultExpiryDay
	}
	if olderThanDays < minExpiryDays {
		return nil, badRequest("older_than_days must be at least %d", minExpiryDays)
	}
	cutoff := s.now().AddDate(0, 0, -olderThanDays)
	n, err := s.repo.DeleteOlderThan(ctx, cutoff)
	if err != nil {
		return nil, internalError("cleanup expired jobs", err)
	}
	return &api.CleanupExpiredResponse{Deleted: n}, nil
}
