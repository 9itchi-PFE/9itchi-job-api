package handlers

import (
	"net/http"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/services"

	"github.com/gin-gonic/gin"
)

// ListBooks: GET /books (user) PFE books, newest first.
func ListBooks(svc services.BookService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var q api.BookListQuery
		if err := c.ShouldBindQuery(&q); err != nil {
			models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: err})
			return
		}
		result, apiErr := svc.List(c.Request.Context(), c.GetString("user_id"), q)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// GetBook: GET /books/:id (user) one PFE book and all its topics.
func GetBook(svc services.BookService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.Get(c.Request.Context(), c.GetString("user_id"), c.Param("id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// CreateBook: POST /internal/books (internal) add a PFE book.
func CreateBook(svc services.BookService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req api.CreateBookRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: err})
			return
		}
		result, apiErr := svc.Create(c.Request.Context(), req)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusCreated, result)
	}
}
