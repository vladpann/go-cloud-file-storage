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

// MoveResource handler renames or moves a resource
func (h *ResourcesHTTPHandler) MoveResource(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ctx, span := tracer.Start(ctx, "ResourcesHTTPHandler.MoveResource")
	defer span.End()

	responseHandler := core_http_response.NewHTTPResponseHandler(h.l, w)

	query := r.URL.Query()
	rawFrom := query.Get("from")
	rawTo := query.Get("to")

	// Get user ID
	userID, ok := core_http_middleware.GetUserIDFromContext(ctx)
	if !ok {
		err := fmt.Errorf("invalid user ID: %w", core_errors.ErrInvalidArgument)
		responseHandler.SpanErrorResponse(span, err, "invalid user ID")
		return
	}

	span.SetAttributes(attribute.String("user.id", userID.String()))

	// Move resource
	resource, err := h.resourcesService.MoveResource(ctx, userID, rawFrom, rawTo)
	if err != nil {
		responseHandler.SpanErrorResponse(span, err, "failed to move resource")
		return
	}

	span.AddEvent("resource moved")
	span.SetStatus(codes.Ok, "move resource successful")

	response := moveResourceResponseFromDomain(resource)

	responseHandler.JSONResponse(response, http.StatusOK)
}
