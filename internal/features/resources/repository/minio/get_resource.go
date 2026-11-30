package resources_repository_minio

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/vladpann/go-cloud-file-storage/internal/core/domain"
	pkgminio "github.com/vladpann/go-cloud-file-storage/pkg/minio"
)

func (r *ResourcesRepository) GetResource(
	ctx context.Context,
	userID uuid.UUID,
	res domain.Resource,
) (domain.Resource, error) {
	ctx, span := tracer.Start(ctx, "ResourcesRepository.GetResource")
	defer span.End()

	key := userRootFolderKey(userID) + res.FullPath()
	operation := "StatObject"
	if res.IsDir() {
		operation = "ListObjects"
	}

	span.SetAttributes(
		attribute.String("user.id", userID.String()),
		attribute.String("storage.system", "minio"),
		attribute.String("storage.operation", operation),
		attribute.String("storage.bucket", r.mc.BucketName()),
		attribute.Bool("resource.is_dir", res.IsDir()),
	)

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if res.IsDir() {
		exists, err := r.mc.FolderExists(ctx, key)
		if err != nil {
			err = fmt.Errorf("minio check folder %q: %w", key, err)
			span.RecordError(err)
			span.SetStatus(codes.Error, "failed to check folder in MinIO")
			return domain.Resource{}, err
		}
		if !exists {
			span.SetStatus(codes.Error, "folder not found")
			return domain.Resource{}, domain.ErrResourceNotFound
		}

		span.SetStatus(codes.Ok, "folder resource found in MinIO")
		return res, nil
	}

	info, err := r.mc.GetObjectInfo(ctx, key)
	if err != nil {
		if errors.Is(err, pkgminio.ErrNotFound) {
			span.SetStatus(codes.Error, "file not found")
			return domain.Resource{}, domain.ErrResourceNotFound
		}

		err = fmt.Errorf("minio stat object %q: %w", key, err)
		span.RecordError(err)
		span.SetStatus(codes.Error, "failed to get file info from MinIO")
		return domain.Resource{}, err
	}

	fileRes, err := domain.NewFile(res.Path, res.Name, info.Size)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "failed to build file resource")
		return domain.Resource{}, err
	}

	span.SetStatus(codes.Ok, "file resource found in MinIO")

	return fileRes, nil
}
