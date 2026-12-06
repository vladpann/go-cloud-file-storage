package resources_transport_http

import (
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	core_errors "github.com/vladpann/go-cloud-file-storage/internal/core/errors"
	core_http_middleware "github.com/vladpann/go-cloud-file-storage/internal/core/transport/http/middleware"
	core_http_response "github.com/vladpann/go-cloud-file-storage/internal/core/transport/http/response"
)

// DownloadResource handler downloads a file or folder as a zip archive
func (h *ResourcesHTTPHandler) DownloadResource(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ctx, span := tracer.Start(ctx, "ResourcesHTTPHandler.DownloadResource")
	defer span.End()

	responseHandler := core_http_response.NewHTTPResponseHandler(h.l, w)

	rawPath := r.URL.Query().Get("path")

	userID, ok := core_http_middleware.GetUserIDFromContext(ctx)
	if !ok {
		err := fmt.Errorf("invalid user ID: %w", core_errors.ErrInvalidArgument)
		responseHandler.SpanErrorResponse(span, err, "invalid user ID")
		return
	}

	span.SetAttributes(
		attribute.String("user.id", userID.String()),
		attribute.String("resource.path", rawPath),
	)

	resourceContent, err := h.resourcesService.DownloadResource(ctx, userID, rawPath)
	if err != nil {
		responseHandler.SpanErrorResponse(span, err, "failed to download resource")
		return
	}
	defer func() {
		if closeErr := resourceContent.Content.Close(); closeErr != nil {
			h.l.Error("failed to close download stream: %v", closeErr)
		}
	}()

	w.Header().Set("Content-Type", "application/octet-stream")
	if disposition := mime.FormatMediaType("attachment", map[string]string{
		"filename": resourceContent.Name,
	}); disposition != "" {
		w.Header().Set("Content-Disposition", disposition)
	}
	if resourceContent.Size != nil {
		w.Header().Set("Content-Length", strconv.FormatInt(*resourceContent.Size, 10))
	}

	w.WriteHeader(http.StatusOK)

	if _, err := io.Copy(w, resourceContent.Content); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "failed to write download stream")
		h.l.Error("failed to write download stream: %v", err)
		return
	}

	span.AddEvent("resource downloaded")
	span.SetStatus(codes.Ok, "download resource successful")
}
