package core_http_response

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"runtime/debug"

	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/vladpann/go-cloud-file-storage/internal/core/domain"
	core_errors "github.com/vladpann/go-cloud-file-storage/internal/core/errors"
	"github.com/vladpann/go-cloud-file-storage/pkg/logger"
)

type HTTPResponseHandler struct {
	l logger.Interface
	w http.ResponseWriter
}

func NewHTTPResponseHandler(
	l logger.Interface,
	w http.ResponseWriter,
) *HTTPResponseHandler {
	return &HTTPResponseHandler{l: l, w: w}
}

func (h *HTTPResponseHandler) JSONResponse(responseBody any, statusCode int) {
	h.w.Header().Set("Content-Type", "application/json")
	h.w.WriteHeader(statusCode)

	if err := json.NewEncoder(h.w).Encode(responseBody); err != nil {
		h.l.Error("write HTTP response", err)
	}
}

func (h *HTTPResponseHandler) NoContentResponse() {
	h.w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPResponseHandler) ErrorResponse(err error, msg string) {
	var (
		statusCode int
		publicErr  string
	)

	switch {
	case errors.Is(err, core_errors.ErrNotFound),
		errors.Is(err, domain.ErrResourceNotFound):
		statusCode = http.StatusNotFound
		publicErr = core_errors.ErrNotFound.Error()
		h.l.Debug(msg, err)
	case errors.Is(err, core_errors.ErrInvalidCredentials):
		statusCode = http.StatusUnauthorized
		publicErr = core_errors.ErrInvalidCredentials.Error()
		h.l.Warn(msg, err)
	case errors.Is(err, core_errors.ErrAlreadyExists),
		errors.Is(err, domain.ErrResourceAlreadyExists):
		statusCode = http.StatusConflict
		publicErr = core_errors.ErrAlreadyExists.Error()
		h.l.Warn(msg, err)
	case errors.Is(err, core_errors.ErrInvalidArgument),
		errors.Is(err, domain.ErrInvalidPath),
		errors.Is(err, domain.ErrInvalidSize),
		errors.Is(err, domain.ErrInvalidSearchQuery):
		statusCode = http.StatusBadRequest
		publicErr = core_errors.ErrInvalidArgument.Error()
		h.l.Warn(msg, err)
	default:
		statusCode = http.StatusInternalServerError
		publicErr = ""
		h.l.Error(msg, err)
	}

	h.errorResponse(statusCode, publicErr, msg)
}

func (h *HTTPResponseHandler) PanicResponse(p any, msg string) {
	h.l.Error(
		fmt.Sprintf("%s: panic=%v, stack=%s", msg, p, debug.Stack()),
		nil,
	)

	h.errorResponse(http.StatusInternalServerError, "", msg)
}

func (h *HTTPResponseHandler) errorResponse(
	statusCode int,
	publicErr string,
	msg string,
) {
	h.JSONResponse(
		ErrorResponse{
			Error:   publicErr,
			Message: msg,
		},
		statusCode,
	)
}

func (h *HTTPResponseHandler) SpanErrorResponse(span trace.Span, err error, msg string) {
	span.RecordError(err)
	span.SetStatus(codes.Error, msg)
	h.ErrorResponse(err, msg)
}
