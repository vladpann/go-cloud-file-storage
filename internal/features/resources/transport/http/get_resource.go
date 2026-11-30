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

// GetResource handler get resource
func (h *ResourcesHTTPHandler) GetResource(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ctx, span := tracer.Start(ctx, "ResourcesHTTPHandler.GetResource")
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

	// Get resource
	resource, err := h.resourcesService.GetResource(ctx, userID, rawPath)
	if err != nil {
		responseHandler.SpanErrorResponse(span, err, "failed to get resource")
		return
	}

	span.AddEvent("resource got")
	span.SetStatus(codes.Ok, "get resource successful")

	response := getResourceResponseFromDomain(resource)

	responseHandler.JSONResponse(response, http.StatusOK)
}
