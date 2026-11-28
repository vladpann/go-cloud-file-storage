package resources_transport_http

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/vladpann/go-cloud-file-storage/internal/core/domain"
	core_errors "github.com/vladpann/go-cloud-file-storage/internal/core/errors"
	core_http_middleware "github.com/vladpann/go-cloud-file-storage/internal/core/transport/http/middleware"
	core_http_response "github.com/vladpann/go-cloud-file-storage/internal/core/transport/http/response"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
)

func (h *ResourcesHTTPHandler) DeleteResource(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ctx, span := tracer.Start(ctx, "ResourcesHTTPHandler.DeleteResource")
	defer span.End()

	responseHandler := core_http_response.NewHTTPResponseHandler(h.l, w)

	rawPath := r.URL.Query().Get("path")

	// Get user ID
	userID, ok := core_http_middleware.GetUserIDFromContext(ctx)
	if !ok {
		err := fmt.Errorf("invalid user ID: %w", core_errors.ErrInvalidArgument)
		span.RecordError(err)
		span.SetStatus(codes.Error, "invalid user ID")
		responseHandler.ErrorResponse(err, "invalid user ID")
		return
	}

	span.SetAttributes(attribute.String("user.id", userID.String()))

	// Delete resource
	err := h.resourcesService.DeleteResource(ctx, userID, rawPath)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrInvalidPath):
			err := fmt.Errorf("invalid path: %w", core_errors.ErrInvalidArgument)
			span.RecordError(err)
			span.SetStatus(codes.Error, "invalid path")
			responseHandler.ErrorResponse(err, "invalid path")
		case errors.Is(err, domain.ErrResourceNotFound):
			err := fmt.Errorf("resource folder not found: %w", core_errors.ErrNotFound)
			span.RecordError(err)
			span.SetStatus(codes.Error, "resource not found")
			responseHandler.ErrorResponse(err, "resource not found")
		default:
			span.RecordError(err)
			span.SetStatus(codes.Error, "failed to delete resource")
			responseHandler.ErrorResponse(err, "failed to delete resource")
		}
		return
	}

	span.AddEvent("resource deleted")
	span.SetStatus(codes.Ok, "delete resource successful")

	responseHandler.NoContentResponse()
}
