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

	// internal endpoints
	internalGroup := r.Group("/")
	internalGroup.Use(InternalAPIKeyMiddleware())
	{
		internalGroup.POST("/internal/jobs/ingest", handlers.IngestJobs(services.Job))
		internalGroup.DELETE("/internal/jobs/expired", handlers.CleanupExpired(services.Job))
		internalGroup.POST("/internal/books", handlers.CreateBook(services.Book))
	}

	// Fallback
	r.NoRoute(handlers.NoRoute)
}
