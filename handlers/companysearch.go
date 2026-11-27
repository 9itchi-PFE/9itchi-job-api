package handlers

import (
	"net/http"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/services"

	"github.com/gin-gonic/gin"
)

// SearchCompanies: POST /internal/companies/search (internal, email-api) the companies whose open offers match terms.
func SearchCompanies(svc services.CompanySearchService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req api.CompanySearchRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			bad(c, err)
			return
		}
		res, apiErr := svc.Search(c.Request.Context(), req)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, res)
	}
}
