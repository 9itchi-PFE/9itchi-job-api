package handlers

import (
	"net/http"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/services"

	"github.com/gin-gonic/gin"
)

func bad(c *gin.Context, err error) {
	models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: err})
}

// ListSources: GET /admin/sources (admin) the careers pages read by the collector and the screen's figures.
func ListSources(svc services.CollectService) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, apiErr := svc.ListSources(c.Request.Context())
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, res)
	}
}

// CreateSource: POST /admin/sources (admin).
func CreateSource(svc services.CollectService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req api.SourceRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			bad(c, err)
			return
		}
		res, apiErr := svc.CreateSource(c.Request.Context(), req)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusCreated, res)
	}
}

// UpdateSource: PATCH /admin/sources/:id (admin).
func UpdateSource(svc services.CollectService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req api.SourceRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			bad(c, err)
			return
		}
		res, apiErr := svc.UpdateSource(c.Request.Context(), c.Param("id"), req)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, res)
	}
}

// DeleteSource: DELETE /admin/sources/:id (admin). Offers already collected stay.
func DeleteSource(svc services.CollectService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if apiErr := svc.DeleteSource(c.Request.Context(), c.Param("id")); apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.Status(http.StatusNoContent)
	}
}

// RunSource: POST /admin/sources/:id/run (admin) « Lancer »: the run goes on in the background (202).
func RunSource(svc services.CollectService) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, apiErr := svc.RunSource(c.Request.Context(), c.Param("id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusAccepted, res)
	}
}

// RunAllSources: POST /admin/sources/run-all (admin) « Tout lancer »: every enabled source starts in the background (202).
func RunAllSources(svc services.CollectService) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, apiErr := svc.RunAll(c.Request.Context())
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusAccepted, res)
	}
}

// RunDueSources: POST /internal/sources/run-due (internal, schedule-api) start the sources that are due.
func RunDueSources(svc services.CollectService) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, apiErr := svc.RunDue(c.Request.Context())
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusAccepted, res)
	}
}

// ListReview: GET /admin/jobs (admin) one tab of the review queue.
func ListReview(svc services.ReviewService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var q api.ReviewQuery
		if err := c.ShouldBindQuery(&q); err != nil {
			bad(c, err)
			return
		}
		res, apiErr := svc.List(c.Request.Context(), q)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, res)
	}
}

// GetReview: GET /admin/jobs/:id (admin) an offer, its origin and its checks.
func GetReview(svc services.ReviewService) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, apiErr := svc.Get(c.Request.Context(), c.Param("id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, res)
	}
}

// EditReview: PATCH /admin/jobs/:id (admin) « Modifier ».
func EditReview(svc services.ReviewService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req api.EditJobRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			bad(c, err)
			return
		}
		res, apiErr := svc.Edit(c.Request.Context(), c.Param("id"), req)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, res)
	}
}

// PublishJob: POST /admin/jobs/:id/publish (admin) « Approuver et publier ».
func PublishJob(svc services.ReviewService) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, apiErr := svc.Publish(c.Request.Context(), c.GetString("user_id"), c.Param("id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, res)
	}
}

// HideJob: POST /admin/jobs/:id/hide (admin) « Masquer aux étudiants ».
func HideJob(svc services.ReviewService) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, apiErr := svc.Hide(c.Request.Context(), c.GetString("user_id"), c.Param("id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, res)
	}
}

// ImportPost: POST /admin/jobs/import (admin) a pasted LinkedIn post becomes an offer to check.
func ImportPost(svc services.ReviewService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req api.ImportPostRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			bad(c, err)
			return
		}
		res, apiErr := svc.ImportPost(c.Request.Context(), req)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusCreated, res)
	}
}
