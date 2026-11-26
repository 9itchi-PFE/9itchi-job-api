package handlers

import (
	"net/http"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/services"

	"github.com/gin-gonic/gin"
)

// ReadOffer: POST /internal/offers/read (internal, email-api) the fields of an offer a student links to; nothing is stored.
func ReadOffer(svc services.OfferReadService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req api.ReadOfferRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			bad(c, err)
			return
		}
		res, apiErr := svc.Read(c.Request.Context(), req)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, res)
	}
}
