package handlers

import (
	"net/http"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/services"

	"github.com/gin-gonic/gin"
)

// GetPreferences: GET /preferences (user) what the student wants.
func GetPreferences(svc services.PreferencesService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.Get(c.Request.Context(), c.GetString("user_id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// SavePreferences: PUT /preferences (user) save what the student wants.
func SavePreferences(svc services.PreferencesService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req api.Preferences
		if err := c.ShouldBindJSON(&req); err != nil {
			models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: err})
			return
		}
		result, apiErr := svc.Save(c.Request.Context(), c.GetString("user_id"), req)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// PreviewPreferences: POST /preferences/preview (user) count the open offers for unsaved choices.
func PreviewPreferences(svc services.PreferencesService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req api.Preferences
		if err := c.ShouldBindJSON(&req); err != nil {
			models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: err})
			return
		}
		result, apiErr := svc.Preview(c.Request.Context(), req)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}
