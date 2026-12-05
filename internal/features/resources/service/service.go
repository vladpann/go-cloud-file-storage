package resources_service

import (
	"context"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel"

	"github.com/vladpann/go-cloud-file-storage/config"
	"github.com/vladpann/go-cloud-file-storage/internal/core/domain"
)

var tracer = otel.Tracer("github.com/vladpann/go-cloud-file-storage/internal/features/resources/service")

type ResourcesService struct {
	cfg                 *config.Config
	resourcesRepository ResourcesRepository
}

type ResourcesRepository interface {
	CreateParentFolder(
		ctx context.Context,
		userID uuid.UUID,
	) error

	CreateEmptyFolder(
		ctx context.Context,
		userID uuid.UUID,
		dir domain.Resource,
	) error

	GetFolderContent(
		ctx context.Context,
		userID uuid.UUID,
		dir string,
	) ([]domain.Resource, error)

	GetResource(
		ctx context.Context,
		userID uuid.UUID,
		res domain.Resource,
	) (domain.Resource, error)

	SearchResources(
		ctx context.Context,
		userID uuid.UUID,
		query string,
	) ([]domain.Resource, error)

	UploadResource(
		ctx context.Context,
		userID uuid.UUID,
		dir string,
		uploads []domain.UploadFile,
	) ([]domain.Resource, error)

	DownloadFile(
		ctx context.Context,
		userID uuid.UUID,
		file domain.Resource,
	) (*domain.ResourceContent, error)

	DownloadFolder(
		ctx context.Context,
		userID uuid.UUID,
		folder domain.Resource,
	) (*domain.ResourceContent, error)

	DeleteResource(
		ctx context.Context,
		userID uuid.UUID,
		res domain.Resource,
	) error

	MoveResource(
		ctx context.Context,
		userID uuid.UUID,
		from domain.Resource,
		to domain.Resource,
	) (domain.Resource, error)
}

func New(
	cfg *config.Config,
	resourcesRepository ResourcesRepository,
) *ResourcesService {
	return &ResourcesService{
		cfg:                 cfg,
		resourcesRepository: resourcesRepository,
	}
}
