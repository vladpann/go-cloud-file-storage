package resources_service

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/vladpann/go-cloud-file-storage/internal/core/domain"
)

func (s *ResourcesService) SearchResources(
	ctx context.Context,
	userID uuid.UUID,
	rawQuery string,
) ([]domain.Resource, error) {
	ctx, span := tracer.Start(ctx, "ResourcesService.SearchResources")
	defer span.End()

	span.SetAttributes(attribute.String("user.id", userID.String()))

	query := strings.TrimSpace(rawQuery)
	if query == "" {
		span.RecordError(domain.ErrInvalidSearchQuery)
		span.SetStatus(codes.Error, "empty search query")
		return nil, domain.ErrInvalidSearchQuery
	}

	resources, err := s.resourcesRepository.SearchResources(ctx, userID, query)
	if err != nil {
		err = fmt.Errorf("resources_service - SearchResources - resourcesRepository.SearchResources: %w", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, "failed to search resources")
		return nil, err
	}

	span.SetStatus(codes.Ok, "resources search successful")

	return resources, nil
}
