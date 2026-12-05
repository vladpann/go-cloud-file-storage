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

func (s *ResourcesService) MoveResource(
	ctx context.Context,
	userID uuid.UUID,
	rawFrom string,
	rawTo string,
) (domain.Resource, error) {
	ctx, span := tracer.Start(ctx, "ResourcesService.MoveResource")
	defer span.End()

	span.SetAttributes(attribute.String("user.id", userID.String()))

	from, err := buildResourceFromPath(rawFrom)
	if err != nil {
		err = fmt.Errorf("resources_service - MoveResource - build source resource: %w", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, "invalid source path")
		return domain.Resource{}, err
	}

	to, err := buildResourceFromPath(rawTo)
	if err != nil {
		err = fmt.Errorf("resources_service - MoveResource - build destination resource: %w", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, "invalid destination path")
		return domain.Resource{}, err
	}

	// A file cannot become a folder and vice versa
	if from.Type != to.Type {
		err = fmt.Errorf("resources_service - MoveResource - resource type mismatch: %w", domain.ErrInvalidPath)
		span.RecordError(err)
		span.SetStatus(codes.Error, "source and destination types differ")
		return domain.Resource{}, err
	}

	// A folder cannot be moved into itself or its own subfolder
	if from.IsDir() && from.FullPath() != to.FullPath() && strings.HasPrefix(to.FullPath(), from.FullPath()) {
		err = fmt.Errorf("resources_service - MoveResource - move folder into itself: %w", domain.ErrInvalidPath)
		span.RecordError(err)
		span.SetStatus(codes.Error, "folder cannot be moved into itself")
		return domain.Resource{}, err
	}

	moved, err := s.resourcesRepository.MoveResource(ctx, userID, from, to)
	if err != nil {
		err = fmt.Errorf("resources_service - MoveResource - resourcesRepository.MoveResource: %w", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, "failed to move resource in repository")
		return domain.Resource{}, err
	}

	span.SetStatus(codes.Ok, "move resource successfully")

	return moved, nil
}

func buildResourceFromPath(rawPath string) (domain.Resource, error) {
	parentPath, name, resType, err := domain.ParseResourcePath(rawPath)
	if err != nil {
		return domain.Resource{}, err
	}

	if resType == domain.ResourceTypeDirectory {
		return domain.NewDirectory(parentPath, name)
	}

	return domain.NewFile(parentPath, name, 0)
}
