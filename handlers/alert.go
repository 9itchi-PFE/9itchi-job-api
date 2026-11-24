package handlers

import (
	"net/http"

	"9itchi-job-api/models"
	"9itchi-job-api/services"

	"github.com/gin-gonic/gin"
)

// SendClosingAlerts: POST /internal/alerts/closing (internal) remind the saved offers that close soon.
func SendClosingAlerts(svc services.AlertService) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, apiErr := svc.SendClosing(c.Request.Context())
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, res)
	}
}

// SendMatchAlerts: POST /internal/alerts/matches (internal) tell the students who have new offers.
func SendMatchAlerts(svc services.AlertService) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, apiErr := svc.SendMatches(c.Request.Context())
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, res)
	}
}
