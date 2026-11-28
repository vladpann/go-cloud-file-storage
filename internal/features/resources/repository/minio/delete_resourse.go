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

func (r *ResourcesRepository) DeleteResource(
	ctx context.Context,
	userID uuid.UUID,
	res domain.Resource,
) error {
	ctx, span := tracer.Start(ctx, "ResourcesRepository.DeleteResource")
	defer span.End()

	key := userRootFolderKey(userID) + res.FullPath()
	operation := "RemoveObject"
	if res.IsDir() {
		operation = "RemoveObjects"
	}

	span.SetAttributes(
		attribute.String("user.id", userID.String()),
		attribute.String("storage.system", "minio"),
		attribute.String("storage.operation", operation),
		attribute.String("storage.bucket", r.mc.BucketName()),
		attribute.Bool("resource.is_dir", res.IsDir()),
	)

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	var err error
	if res.IsDir() {
		err = r.mc.DeleteFolder(ctx, key)
	} else {
		err = r.mc.DeleteObject(ctx, key)
	}

	if err != nil {
		if errors.Is(err, pkgminio.ErrNotFound) {
			span.SetStatus(codes.Error, "resource not found")
			return domain.ErrResourceNotFound
		}

		err = fmt.Errorf("minio delete resource %q: %w", key, err)
		span.RecordError(err)
		span.SetStatus(codes.Error, "failed to delete resource in MinIO")
		return err
	}

	span.SetStatus(codes.Ok, "resource deleted from MinIO")

	return nil
}
