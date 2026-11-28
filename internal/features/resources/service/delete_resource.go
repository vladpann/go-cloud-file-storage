package resources_service

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/vladpann/go-cloud-file-storage/internal/core/domain"
)

func (s *ResourcesService) DeleteResource(
	ctx context.Context,
	userID uuid.UUID,
	rawPath string,
) error {
	ctx, span := tracer.Start(ctx, "ResourcesService.CreateParentFolder")
	defer span.End()

	span.SetAttributes(attribute.String("user.id", userID.String()))

	// Parses a full path
	parentPath, name, resType, err := domain.ParseResourcePath(rawPath)
	if err != nil {
		return err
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
			"resources_service - DeleteResource - build resource: %w",
			err,
		)
		span.RecordError(err)
		span.SetStatus(codes.Error, "failed to build domain resource")
		return err
	}

	if err := s.resourcesRepository.DeleteResource(ctx, userID, res); err != nil {
		err = fmt.Errorf("resource_service - DeleteResource - resources.Repository.DeleteResourse: %w", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, "failed to delete resource in repository")
		return err
	}

	span.SetStatus(codes.Ok, "delete resource successfully")

	return nil
}
