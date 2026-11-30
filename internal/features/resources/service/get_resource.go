package resources_service

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/vladpann/go-cloud-file-storage/internal/core/domain"
)

func (s *ResourcesService) GetResource(
	ctx context.Context,
	userID uuid.UUID,
	rawPath string,
) (domain.Resource, error) {
	ctx, span := tracer.Start(ctx, "ResourcesService.GetResource")
	defer span.End()

	span.SetAttributes(attribute.String("user.id", userID.String()))

	// Parses a full path
	parentPath, name, resType, err := domain.ParseResourcePath(rawPath)
	if err != nil {
		return domain.Resource{}, err
	}

	var res domain.Resource
	switch resType {
	case domain.ResourceTypeDirectory:
		res, err = domain.NewDirectory(parentPath, name)
	case domain.ResourceTypeFile:
		res, err = domain.NewFile(parentPath, name, 0)
	default:
		err = domain.ErrInvalidPath
	}
	if err != nil {
		err = fmt.Errorf(
			"resources_service - GetResource - build resource: %w",
			err,
		)
		span.RecordError(err)
		span.SetStatus(codes.Error, "failed to build domain resource")
		return domain.Resource{}, err
	}

	resource, err := s.resourcesRepository.GetResource(ctx, userID, res)
	if err != nil {
		err = fmt.Errorf("resource_service - GetResource - resourcesRepository.GetResource: %w", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, "failed to get resource in repository")
		return domain.Resource{}, err
	}

	span.SetStatus(codes.Ok, "get resource successfully")

	return resource, nil
}
