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

// SearchResources handler get search resources
func (h *ResourcesHTTPHandler) SearchResources(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ctx, span := tracer.Start(ctx, "ResourcesHTTPHandler.SearchResources")
	defer span.End()

	responseHandler := core_http_response.NewHTTPResponseHandler(h.l, w)

	rawQuery := r.URL.Query().Get("query")

	userID, ok := core_http_middleware.GetUserIDFromContext(ctx)
	if !ok {
		err := fmt.Errorf("invalid user ID: %w", core_errors.ErrInvalidArgument)
		responseHandler.SpanErrorResponse(span, err, "invalid user ID")
		return
	}

	span.SetAttributes(attribute.String("user.id", userID.String()))

	resources, err := h.resourcesService.SearchResources(ctx, userID, rawQuery)
	if err != nil {
		responseHandler.SpanErrorResponse(span, err, "failed to search resources")
		return
	}

	span.AddEvent("resources search completed")
	span.SetStatus(codes.Ok, "search resources successful")

	response := searchResourcesResponseFromDomain(resources)

	responseHandler.JSONResponse(response, http.StatusOK)
}
