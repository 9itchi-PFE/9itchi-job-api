package handlers

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"time"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/services"

	"github.com/gin-gonic/gin"
)

// ListAdminBooks: GET /admin/books (admin) every PFE book, in any state.
func ListAdminBooks(svc services.BookAdminService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var q api.AdminBookListQuery
		if err := c.ShouldBindQuery(&q); err != nil {
			models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: errors.New("status must be a book state, page and page_size positive numbers (page_size at most 100)")})
			return
		}
		result, apiErr := svc.List(c.Request.Context(), q)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// GetAdminBook: GET /admin/books/:id (admin) one book and its topics to check.
func GetAdminBook(svc services.BookAdminService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.Get(c.Request.Context(), c.Param("id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// ImportBook: POST /admin/books/import (admin) multipart: `file` (a PDF, 20 MB at most) and, optionally, `company`.
// The book is stored and read in the background: 202.
func ImportBook(svc services.BookAdminService) gin.HandlerFunc {
	return func(c *gin.Context) {
		tooLarge := &models.ApiError{Code: http.StatusRequestEntityTooLarge, Error: errors.New("the PDF is larger than 20 MB")}
		// A little room for the other parts of the form.
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, api.MaxBookPDF+(1<<20))
		fh, err := c.FormFile("file")
		if err != nil {
			var big *http.MaxBytesError
			if errors.As(err, &big) {
				models.FormatError(c, tooLarge)
				return
			}
			models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: errors.New("file is required (multipart field `file`)")})
			return
		}
		if fh.Size > api.MaxBookPDF {
			models.FormatError(c, tooLarge)
			return
		}
		f, err := fh.Open()
		if err != nil {
			models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: errors.New("file could not be read")})
			return
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, api.MaxBookPDF+1))
		if err != nil {
			models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: errors.New("file could not be read")})
			return
		}
		result, apiErr := svc.Import(c.Request.Context(), c.GetString("user_id"), fh.Filename, data, c.PostForm("company"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusAccepted, result)
	}
}

// RetryBook: POST /admin/books/:id/retry (admin) read the stored PDF again: 202.
func RetryBook(svc services.BookAdminService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.Retry(c.Request.Context(), c.Param("id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusAccepted, result)
	}
}

// EditBook: PATCH /admin/books/:id (admin) the book and what its unpublished topics have in common.
func EditBook(svc services.BookAdminService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req api.EditBookRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: err})
			return
		}
		result, apiErr := svc.Edit(c.Request.Context(), c.Param("id"), req)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// PublishBook: POST /admin/books/:id/publish (admin) show the book and the chosen topics to students.
func PublishBook(svc services.BookAdminService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req api.PublishBookRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: err})
			return
		}
		result, apiErr := svc.Publish(c.Request.Context(), c.GetString("user_id"), c.Param("id"), req)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// DeleteBook: DELETE /admin/books/:id (admin) drop a book that was never published.
func DeleteBook(svc services.BookAdminService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if apiErr := svc.Delete(c.Request.Context(), c.Param("id")); apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.Status(http.StatusNoContent)
	}
}

// ArchiveBook: POST /admin/books/:id/archive (admin): the book and its published topics leave the students' view.
func ArchiveBook(svc services.BookAdminService) gin.HandlerFunc {
	return func(c *gin.Context) {
		b, apiErr := svc.Archive(c.Request.Context(), c.Param("id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, b)
	}
}

// UnarchiveBook: POST /admin/books/:id/unarchive (admin): an archived book is published again.
func UnarchiveBook(svc services.BookAdminService) gin.HandlerFunc {
	return func(c *gin.Context) {
		b, apiErr := svc.Unarchive(c.Request.Context(), c.Param("id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, b)
	}
}

// BookPDF: GET /admin/books/:id/pdf (admin, any book) and GET /books/:id/pdf (user, published books): the PDF kept
// by 9itchi. It is shown in the browser, never run: the type is fixed and sniffing is off.
func BookPDF(svc services.BookAdminService, forStudent bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		f, apiErr := svc.File(c.Request.Context(), c.Param("id"), forStudent)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.Header("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": f.Filename}))
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Cache-Control", "private, max-age=3600")
		c.Header("Content-Type", "application/pdf")
		// A book's PDF never changes: its id and size name it. ServeContent answers byte ranges (a viewer reads
		// the pages it shows, not the whole file) and If-None-Match / If-Range.
		c.Header("ETag", fmt.Sprintf(`"%s-%d"`, f.BookID, len(f.Data)))
		http.ServeContent(c.Writer, c.Request, "", time.Time{}, bytes.NewReader(f.Data))
	}
}

// BooksHealth: GET /internal/health/books (internal) failed or stuck book readings, for the watch.
func BooksHealth(svc services.BookAdminService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.Health(c.Request.Context())
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// StartAutoPublish: POST /admin/books/auto-publish (admin) and /internal/books/auto-publish (x-api-key, schedule-api
// hourly) start the backlog run in the background: 202 {"started"}, false when a run already goes on.
func StartAutoPublish(svc services.AutoPublishService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.Start(c.Request.Context())
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusAccepted, result)
	}
}

// AutoPublishProgress: GET /admin/books/auto-publish (admin) the current or last backlog run of this instance.
func AutoPublishProgress(svc services.AutoPublishService) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, svc.Progress())
	}
}
