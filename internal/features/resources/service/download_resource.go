package resources_service

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/vladpann/go-cloud-file-storage/internal/core/domain"
)

func (s *ResourcesService) DownloadResource(
	ctx context.Context,
	userID uuid.UUID,
	rawPath string,
) (*domain.ResourceContent, error) {
	parentPath, name, resType, err := domain.ParseResourcePath(rawPath)
	if err != nil {
		return nil, fmt.Errorf("parse resource path: %w", err)
	}

	switch resType {
	case domain.ResourceTypeFile:
		file, err := domain.NewFile(parentPath, name, 0)
		if err != nil {
			return nil, domain.ErrInvalidPath
		}
		return s.resourcesRepository.DownloadFile(ctx, userID, file)
	case domain.ResourceTypeDirectory:
		folder, err := domain.NewDirectory(parentPath, name)
		if err != nil {
			return nil, domain.ErrInvalidPath
		}
		return s.resourcesRepository.DownloadFolder(ctx, userID, folder)
	default:
		return nil, domain.ErrInvalidPath
	}
}
