package handlers

import (
	"errors"
	"io"
	"net/http"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/services"

	"github.com/gin-gonic/gin"
)

// ListJobs: GET /jobs (user) search with keyword/location/contract/date filters.
func ListJobs(svc services.JobService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var q api.ListJobsQuery
		if err := c.ShouldBindQuery(&q); err != nil {
			models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: err})
			return
		}
		result, apiErr := svc.ListJobs(c.Request.Context(), c.GetString("user_id"), q)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// RecommendedJobs: GET /jobs/recommended (user) AI-matched offers for the profile.
func RecommendedJobs(svc services.JobService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.RecommendedJobs(c.Request.Context(), c.GetString("user_id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// GetJob: GET /jobs/:id (user) job detail.
func GetJob(svc services.JobService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.GetJob(c.Request.Context(), c.GetString("user_id"), c.Param("id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// PublicJob: GET /public/jobs/:id (no account) a published offer, as shown on a shared link.
func PublicJob(svc services.JobService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.PublicJob(c.Request.Context(), c.Param("id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.Header("Cache-Control", "public, max-age=300")
		c.JSON(http.StatusOK, result)
	}
}

// PublicJobPage: GET /public/jobs/:id/page (public) the PFE book page the topic was read from, as a PNG too small to
// read (the shared offer page shows it blurred under « Crée ton compte pour la lire »).
func PublicJobPage(svc services.BookPreviewService) gin.HandlerFunc {
	return func(c *gin.Context) {
		png, apiErr := svc.Page(c.Request.Context(), c.Param("id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.Header("Cache-Control", "public, max-age=86400")
		c.Data(http.StatusOK, "image/png", png)
	}
}

// PublicIndex: GET /public/jobs (public) the published offers still open, for the sitemap of the site.
func PublicIndex(svc services.JobService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.PublicIndex(c.Request.Context())
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.Header("Cache-Control", "public, max-age=3600")
		c.JSON(http.StatusOK, result)
	}
}

// PublicOffers: GET /public/offers (public) published open offers by page, for all, one city or one company.
func PublicOffers(svc services.JobService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var q api.PublicOffersQuery
		if err := c.ShouldBindQuery(&q); err != nil {
			models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: errors.New("invalid query")})
			return
		}
		result, apiErr := svc.PublicOffers(c.Request.Context(), q)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.Header("Cache-Control", "public, max-age=600")
		c.JSON(http.StatusOK, result)
	}
}

// ApplyInfo: GET /internal/jobs/:id (internal) a published offer with the recruiter's address.
func ApplyInfo(svc services.JobService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.ApplyInfo(c.Request.Context(), c.Param("id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// IngestJobs: POST /internal/jobs/ingest (internal) bulk upsert from scrapers with dedup.
func IngestJobs(svc services.JobService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req api.IngestJobsRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: err})
			return
		}
		result, apiErr := svc.IngestJobs(c.Request.Context(), req)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// CleanupExpired: DELETE /internal/jobs/expired (internal) remove expired offers.
func CleanupExpired(svc services.JobService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var q api.CleanupExpiredQuery
		if err := c.ShouldBindQuery(&q); err != nil {
			models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: err})
			return
		}
		result, apiErr := svc.CleanupExpired(c.Request.Context(), q.OlderThanDays)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// JobCounts: GET /jobs/counts (user) open offers, offers for the user, saved offers and offers posted today.
func JobCounts(svc services.JobService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.Counts(c.Request.Context(), c.GetString("user_id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// SimilarJobs: GET /jobs/:id/similar (user) open offers close to this one.
func SimilarJobs(svc services.JobService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var q api.SimilarJobsQuery
		if err := c.ShouldBindQuery(&q); err != nil {
			models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: err})
			return
		}
		result, apiErr := svc.Similar(c.Request.Context(), c.GetString("user_id"), c.Param("id"), q.Limit)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// SaveJob: PUT /jobs/:id/save (user) keep an offer; saving twice is fine.
func SaveJob(svc services.JobService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if apiErr := svc.Save(c.Request.Context(), c.GetString("user_id"), c.Param("id")); apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.Status(http.StatusNoContent)
	}
}

// UnsaveJob: DELETE /jobs/:id/save (user) forget a saved offer; forgetting twice is fine.
func UnsaveJob(svc services.JobService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if apiErr := svc.Unsave(c.Request.Context(), c.GetString("user_id"), c.Param("id")); apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.Status(http.StatusNoContent)
	}
}

// logoMultipartOverhead is room for the multipart headers around the logo.
const logoMultipartOverhead = 64 << 10

// ListLogos: GET /public/logos (anyone) every company that has a logo, with the version to put in its URL.
func ListLogos(svc services.LogoService) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, apiErr := svc.List(c.Request.Context())
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.Header("Cache-Control", "public, max-age=300")
		c.JSON(http.StatusOK, res)
	}
}

// GetLogo: GET /public/logos/:key (anyone) a company's logo, PNG. The URL carries ?v=<version>, so it is cached long.
func GetLogo(svc services.LogoService) gin.HandlerFunc {
	return func(c *gin.Context) {
		data, apiErr := svc.Get(c.Request.Context(), c.Param("key"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.Header("Cache-Control", "public, max-age=2592000, immutable")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Data(http.StatusOK, "image/png", data)
	}
}

// UploadLogo: PUT /admin/logos (admin) multipart fields "company" and "file" (PNG, JPEG or WebP, 2 MB max).
func UploadLogo(svc services.LogoService) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, services.MaxLogoBytes+logoMultipartOverhead)
		header, err := c.FormFile("file")
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				models.FormatError(c, &models.ApiError{Code: http.StatusRequestEntityTooLarge, Error: errors.New("logo too large (max 2 MB)")})
				return
			}
			models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: errors.New("multipart field 'file' is required")})
			return
		}
		f, err := header.Open()
		if err != nil {
			models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: errors.New("could not read file")})
			return
		}
		defer f.Close()
		res, apiErr := svc.Upload(c.Request.Context(), c.GetString("user_id"), c.PostForm("company"), f)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, res)
	}
}

// DeleteLogo: DELETE /admin/logos?company= (admin) removes a company's logo; its offers show its initials again.
func DeleteLogo(svc services.LogoService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if apiErr := svc.Delete(c.Request.Context(), c.Query("company")); apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.Status(http.StatusNoContent)
	}
}

// FindLogo: POST /admin/logos/find (admin) {"company"} looks for the company's logo now (book cover, website, icon
// services); 404 when nothing is found, 409 when the team already uploaded one.
func FindLogo(svc services.LogoFinderService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req api.LogoFindRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: err})
			return
		}
		res, apiErr := svc.Find(c.Request.Context(), req.Company)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, res)
	}
}

// FillLogos: POST /internal/logos/fill (x-api-key, schedule-api hourly) {"limit"} starts trying the queued companies
// whose turn has come, one at a time, in the background: 202 {"started"}, false when a batch is already running. The
// body may be empty.
func FillLogos(svc services.LogoFinderService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req api.LogoFillRequest
		if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
			models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: err})
			return
		}
		res, apiErr := svc.StartFill(req.Limit)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusAccepted, res)
	}
}
