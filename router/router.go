package router

import (
	"9itchi-job-api/core"
	"9itchi-job-api/handlers"
	"9itchi-job-api/services"

	"github.com/gin-gonic/gin"
)

func InitializeRouter(services *services.Services) *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery())

	initializeMiddlewares(r)
	initializeRoutes(r, services)

	return r
}

func initializeRoutes(r *gin.Engine, services *services.Services) {
	// Health endpoints
	r.GET("/", handlers.GetHealth)
	r.GET("/health", handlers.GetHealth)
	// Public: an offer shared by link, for someone with no account.
	r.GET("/public/jobs", handlers.PublicIndex(services.Job))
	r.GET("/public/jobs/:id", handlers.PublicJob(services.Job))
	r.GET("/public/jobs/:id/page", handlers.PublicJobPage(services.BookPreview))
	r.GET("/public/offers", handlers.PublicOffers(services.Job))
	r.GET("/public/logos", handlers.ListLogos(services.Logo))
	r.GET("/public/logos/:key", handlers.GetLogo(services.Logo))

	// user endpoints; the admin closes the books and alerts sections per plan (quota key at 0 = 402). Only actions are
	// closed: a student without the section still sees the books and their preferences (reads stay open).
	access := newAccessCache(quotaSource(services))
	books := access.RequireAccess(core.QuotaAppBooks)
	alerts := access.RequireAccess(core.QuotaAppAlerts)
	userGroup := r.Group("/")
	userGroup.Use(AuthMiddleware())
	{
		userGroup.GET("/jobs", handlers.ListJobs(services.Job))
		userGroup.GET("/preferences", handlers.GetPreferences(services.Preferences))
		userGroup.PUT("/preferences", alerts, handlers.SavePreferences(services.Preferences))
		userGroup.POST("/preferences/preview", alerts, handlers.PreviewPreferences(services.Preferences))
		userGroup.GET("/jobs/recommended", handlers.RecommendedJobs(services.Job))
		userGroup.GET("/jobs/counts", handlers.JobCounts(services.Job))
		userGroup.GET("/jobs/:id", handlers.GetJob(services.Job))
		userGroup.GET("/jobs/:id/similar", handlers.SimilarJobs(services.Job))
		userGroup.PUT("/jobs/:id/save", handlers.SaveJob(services.Job))
		userGroup.DELETE("/jobs/:id/save", handlers.UnsaveJob(services.Job))
		userGroup.GET("/books", handlers.ListBooks(services.Book))
		userGroup.GET("/books/:id", handlers.GetBook(services.Book))
		userGroup.GET("/books/:id/pdf", books, handlers.BookPDF(services.BookAdmin, true))
	}

	// admin endpoints
	adminGroup := r.Group("/admin")
	adminGroup.Use(AuthMiddleware(), RequireRole("admin"))
	{
		adminGroup.GET("/sources", handlers.ListSources(services.Collect))
		adminGroup.POST("/sources", handlers.CreateSource(services.Collect))
		adminGroup.POST("/sources/run-all", handlers.RunAllSources(services.Collect))
		adminGroup.PATCH("/sources/:id", handlers.UpdateSource(services.Collect))
		adminGroup.DELETE("/sources/:id", handlers.DeleteSource(services.Collect))
		adminGroup.POST("/sources/:id/run", handlers.RunSource(services.Collect))
		adminGroup.GET("/jobs", handlers.ListReview(services.Review))
		adminGroup.POST("/jobs/import", handlers.ImportPost(services.Review))
		adminGroup.GET("/jobs/:id", handlers.GetReview(services.Review))
		adminGroup.PATCH("/jobs/:id", handlers.EditReview(services.Review))
		adminGroup.POST("/jobs/:id/publish", handlers.PublishJob(services.Review))
		adminGroup.POST("/jobs/:id/hide", handlers.HideJob(services.Review))
		adminGroup.GET("/books", handlers.ListAdminBooks(services.BookAdmin))
		adminGroup.POST("/books/import", handlers.ImportBook(services.BookAdmin))
		adminGroup.GET("/books/:id", handlers.GetAdminBook(services.BookAdmin))
		adminGroup.PATCH("/books/:id", handlers.EditBook(services.BookAdmin))
		adminGroup.DELETE("/books/:id", handlers.DeleteBook(services.BookAdmin))
		adminGroup.POST("/books/:id/retry", handlers.RetryBook(services.BookAdmin))
		adminGroup.POST("/books/:id/publish", handlers.PublishBook(services.BookAdmin))
		adminGroup.POST("/books/:id/archive", handlers.ArchiveBook(services.BookAdmin))
		adminGroup.POST("/books/:id/unarchive", handlers.UnarchiveBook(services.BookAdmin))
		adminGroup.GET("/books/:id/pdf", handlers.BookPDF(services.BookAdmin, false))
		adminGroup.POST("/books/auto-publish", handlers.StartAutoPublish(services.AutoPublish))
		adminGroup.GET("/books/auto-publish", handlers.AutoPublishProgress(services.AutoPublish))
		adminGroup.PUT("/logos", handlers.UploadLogo(services.Logo))
		adminGroup.DELETE("/logos", handlers.DeleteLogo(services.Logo))
		adminGroup.POST("/logos/find", handlers.FindLogo(services.LogoFinder))
	}

	// internal endpoints
	internalGroup := r.Group("/")
	internalGroup.Use(InternalAPIKeyMiddleware())
	{
		internalGroup.DELETE("/internal/users/:id", handlers.EraseUser(services.Erase))
		internalGroup.GET("/internal/jobs/:id", handlers.ApplyInfo(services.Job))
		internalGroup.POST("/internal/jobs/ingest", handlers.IngestJobs(services.Job))
		internalGroup.DELETE("/internal/jobs/expired", handlers.CleanupExpired(services.Job))
		internalGroup.POST("/internal/books", handlers.CreateBook(services.Book))
		internalGroup.POST("/internal/sources/run-due", handlers.RunDueSources(services.Collect))
		internalGroup.POST("/internal/alerts/closing", handlers.SendClosingAlerts(services.Alert))
		internalGroup.POST("/internal/alerts/matches", handlers.SendMatchAlerts(services.Alert))
		internalGroup.POST("/internal/offers/read", handlers.ReadOffer(services.OfferRead))
		internalGroup.POST("/internal/companies/search", handlers.SearchCompanies(services.CompanySearch))
		internalGroup.POST("/internal/logos/fill", handlers.FillLogos(services.LogoFinder))
		internalGroup.POST("/internal/books/auto-publish", handlers.StartAutoPublish(services.AutoPublish))
		internalGroup.GET("/internal/health/books", handlers.BooksHealth(services.BookAdmin))
	}

	// Fallback
	r.NoRoute(handlers.NoRoute)
}

// quotaSource is the payments-api client, or nil when none is wired (no section closed).
func quotaSource(s *services.Services) core.QuotaSource {
	if s == nil || s.Clients == nil || s.Clients.Payments == nil {
		return nil
	}
	return s.Clients.Payments
}
