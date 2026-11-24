package router

import (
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

	// user endpoints
	userGroup := r.Group("/")
	userGroup.Use(AuthMiddleware())
	{
		userGroup.GET("/jobs", handlers.ListJobs(services.Job))
		userGroup.GET("/preferences", handlers.GetPreferences(services.Preferences))
		userGroup.PUT("/preferences", handlers.SavePreferences(services.Preferences))
		userGroup.POST("/preferences/preview", handlers.PreviewPreferences(services.Preferences))
		userGroup.GET("/jobs/recommended", handlers.RecommendedJobs(services.Job))
		userGroup.GET("/jobs/counts", handlers.JobCounts(services.Job))
		userGroup.GET("/jobs/:id", handlers.GetJob(services.Job))
		userGroup.GET("/jobs/:id/similar", handlers.SimilarJobs(services.Job))
		userGroup.PUT("/jobs/:id/save", handlers.SaveJob(services.Job))
		userGroup.DELETE("/jobs/:id/save", handlers.UnsaveJob(services.Job))
		userGroup.GET("/books", handlers.ListBooks(services.Book))
		userGroup.GET("/books/:id", handlers.GetBook(services.Book))
	}

	// admin endpoints
	adminGroup := r.Group("/admin")
	adminGroup.Use(AuthMiddleware(), RequireRole("admin"))
	{
		adminGroup.GET("/sources", handlers.ListSources(services.Collect))
		adminGroup.POST("/sources", handlers.CreateSource(services.Collect))
		adminGroup.PATCH("/sources/:id", handlers.UpdateSource(services.Collect))
		adminGroup.DELETE("/sources/:id", handlers.DeleteSource(services.Collect))
		adminGroup.POST("/sources/:id/run", handlers.RunSource(services.Collect))
		adminGroup.GET("/jobs", handlers.ListReview(services.Review))
		adminGroup.POST("/jobs/import", handlers.ImportPost(services.Review))
		adminGroup.GET("/jobs/:id", handlers.GetReview(services.Review))
		adminGroup.PATCH("/jobs/:id", handlers.EditReview(services.Review))
		adminGroup.POST("/jobs/:id/publish", handlers.PublishJob(services.Review))
		adminGroup.POST("/jobs/:id/hide", handlers.HideJob(services.Review))
	}

	// internal endpoints
	internalGroup := r.Group("/")
	internalGroup.Use(InternalAPIKeyMiddleware())
	{
		internalGroup.GET("/internal/jobs/:id", handlers.ApplyInfo(services.Job))
		internalGroup.POST("/internal/jobs/ingest", handlers.IngestJobs(services.Job))
		internalGroup.DELETE("/internal/jobs/expired", handlers.CleanupExpired(services.Job))
		internalGroup.POST("/internal/books", handlers.CreateBook(services.Book))
		internalGroup.POST("/internal/sources/run-due", handlers.RunDueSources(services.Collect))
		internalGroup.POST("/internal/alerts/closing", handlers.SendClosingAlerts(services.Alert))
		internalGroup.POST("/internal/alerts/matches", handlers.SendMatchAlerts(services.Alert))
	}

	// Fallback
	r.NoRoute(handlers.NoRoute)
}
