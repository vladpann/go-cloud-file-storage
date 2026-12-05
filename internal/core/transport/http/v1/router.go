package core_http_v1

import (
	"github.com/go-chi/chi/v5"

	"github.com/vladpann/go-cloud-file-storage/pkg/logger"
)

// NewRoutes registers all v1 API routes
func NewRoutes(apiV1Group chi.Router, v1Transports *V1, l logger.Interface) {
	// Auth routes
	apiV1Group.Route("/auth", func(r chi.Router) {
		// Public routes
		r.Post("/sign-up", v1Transports.Users.SignUp)
		r.Post("/sign-in", v1Transports.Users.SignIn)

		// Protected routes (require authentication)
		r.With(v1Transports.Users.AuthMiddleware()).Post("/sign-out", v1Transports.Users.SignOut)
	})

	// User routes
	apiV1Group.Route("/user", func(r chi.Router) {
		r.With(v1Transports.Users.AuthMiddleware()).Get("/me", v1Transports.Users.Me)
	})

	// Resource routes
	apiV1Group.Group(func(r chi.Router) {
		r.Use(v1Transports.Users.AuthMiddleware())
		r.Post("/directory", v1Transports.Resources.CreateEmptyFolder)
		r.Get("/directory", v1Transports.Resources.GetFolderContent)
		r.Get("/resource", v1Transports.Resources.GetResource)
		r.Get("/resource/search", v1Transports.Resources.SearchResources)
		r.Get("/resource/download", v1Transports.Resources.DownloadResource)
		r.Post("/resource/move", v1Transports.Resources.MoveResource)
		r.Post("/resource", v1Transports.Resources.UploadResource)
		r.Delete("/resource", v1Transports.Resources.DeleteResource)
	})
}
