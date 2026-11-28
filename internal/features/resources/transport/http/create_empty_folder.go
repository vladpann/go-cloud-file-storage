package resources_transport_http

import (
	"fmt"
	"net/http"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	core_errors "github.com/vladpann/go-cloud-file-storage/internal/core/errors"
	core_http_middleware "github.com/vladpann/go-cloud-file-storage/internal/core/transport/http/middleware"
	core_http_response "github.com/vladpann/go-cloud-file-storage/internal/core/transport/http/response"
)

// CreateEmptyFolder handler create empty folder
func (h *ResourcesHTTPHandler) CreateEmptyFolder(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ctx, span := tracer.Start(ctx, "ResourcesHTTPHandler.CreateEmptyFolder")
	defer span.End()

	responseHandler := core_http_response.NewHTTPResponseHandler(h.l, w)

	rawPath := r.URL.Query().Get("path")

	// Get user ID
	userID, ok := core_http_middleware.GetUserIDFromContext(ctx)
	if !ok {
		err := fmt.Errorf("invalid user ID: %w", core_errors.ErrInvalidArgument)
		responseHandler.SpanErrorResponse(span, err, "invalid user ID")
		return
	}

	span.SetAttributes(attribute.String("user.id", userID.String()))

	// Create empty folder
	resource, err := h.resourcesService.CreateEmptyFolder(ctx, userID, rawPath)
	if err != nil {
		responseHandler.SpanErrorResponse(span, err, "failed to create empty folder")
		return
	}

	span.AddEvent("empty folder created")
	span.SetStatus(codes.Ok, "create empty folder successful")

	response := createEmptyFolderResponseFromDomain(resource)

	responseHandler.JSONResponse(response, http.StatusCreated)
}
