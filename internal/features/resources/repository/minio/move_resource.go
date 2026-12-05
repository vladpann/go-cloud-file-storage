package resources_repository_minio

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/vladpann/go-cloud-file-storage/internal/core/domain"
	pkgminio "github.com/vladpann/go-cloud-file-storage/pkg/minio"
)

func (r *ResourcesRepository) MoveResource(
	ctx context.Context,
	userID uuid.UUID,
	from domain.Resource,
	to domain.Resource,
) (domain.Resource, error) {
	ctx, span := tracer.Start(ctx, "ResourcesRepository.MoveResource")
	defer span.End()

	rootKey := userRootFolderKey(userID)
	srcKey := rootKey + from.FullPath()
	dstKey := rootKey + to.FullPath()

	span.SetAttributes(
		attribute.String("user.id", userID.String()),
		attribute.String("storage.system", "minio"),
		attribute.String("storage.operation", "CopyObject"),
		attribute.String("storage.bucket", r.mc.BucketName()),
		attribute.Bool("resource.is_dir", from.IsDir()),
	)

	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	var (
		moved domain.Resource
		err   error
	)
	if from.IsDir() {
		moved, err = r.moveFolder(ctx, rootKey, srcKey, dstKey, to)
	} else {
		moved, err = r.moveFile(ctx, rootKey, srcKey, dstKey, to)
	}
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "failed to move resource in MinIO")
		return domain.Resource{}, err
	}

	span.SetStatus(codes.Ok, "resource moved in MinIO")

	return moved, nil
}

func (r *ResourcesRepository) moveFile(
	ctx context.Context,
	rootKey, srcKey, dstKey string,
	to domain.Resource,
) (domain.Resource, error) {
	info, err := r.mc.GetObjectInfo(ctx, srcKey)
	if err != nil {
		if errors.Is(err, pkgminio.ErrNotFound) {
			return domain.Resource{}, domain.ErrResourceNotFound
		}
		return domain.Resource{}, fmt.Errorf("minio stat object %q: %w", srcKey, err)
	}

	if err := r.ensureMoveTarget(ctx, rootKey, dstKey, to); err != nil {
		return domain.Resource{}, err
	}

	if err := r.mc.CopyObject(ctx, srcKey, dstKey); err != nil {
		if errors.Is(err, pkgminio.ErrNotFound) {
			return domain.Resource{}, domain.ErrResourceNotFound
		}
		return domain.Resource{}, fmt.Errorf("minio copy object %q: %w", srcKey, err)
	}

	if err := r.mc.DeleteObject(ctx, srcKey); err != nil && !errors.Is(err, pkgminio.ErrNotFound) {
		if rbErr := r.rollbackUploadedObjects(ctx, []string{dstKey}); rbErr != nil {
			err = errors.Join(err, rbErr)
		}
		return domain.Resource{}, fmt.Errorf("minio delete source object %q: %w", srcKey, err)
	}

	return domain.NewFile(to.Path, to.Name, info.Size)
}

func (r *ResourcesRepository) moveFolder(
	ctx context.Context,
	rootKey, srcKey, dstKey string,
	to domain.Resource,
) (domain.Resource, error) {
	exists, err := r.mc.FolderExists(ctx, srcKey)
	if err != nil {
		return domain.Resource{}, fmt.Errorf("minio check folder %q: %w", srcKey, err)
	}
	if !exists {
		return domain.Resource{}, domain.ErrResourceNotFound
	}

	if err := r.ensureMoveTarget(ctx, rootKey, dstKey, to); err != nil {
		return domain.Resource{}, err
	}

	objects, err := r.mc.ListAllObjects(ctx, srcKey)
	if err != nil {
		return domain.Resource{}, fmt.Errorf("minio list folder %q: %w", srcKey, err)
	}

	if err := r.mc.CreateFolder(ctx, dstKey); err != nil {
		if errors.Is(err, pkgminio.ErrAlreadyExists) {
			return domain.Resource{}, domain.ErrResourceAlreadyExists
		}
		return domain.Resource{}, fmt.Errorf("minio create folder %q: %w", dstKey, err)
	}

	copiedKeys := []string{dstKey}
	for i := range objects {
		objKey := objects[i].Key
		newKey := dstKey + strings.TrimPrefix(objKey, srcKey)

		if err := r.mc.CopyObject(ctx, objKey, newKey); err != nil {
			if rbErr := r.rollbackUploadedObjects(ctx, copiedKeys); rbErr != nil {
				err = errors.Join(err, rbErr)
			}
			return domain.Resource{}, fmt.Errorf("minio copy object %q: %w", objKey, err)
		}
		copiedKeys = append(copiedKeys, newKey)
	}

	if err := r.mc.DeleteFolder(ctx, srcKey); err != nil && !errors.Is(err, pkgminio.ErrNotFound) {
		return domain.Resource{}, fmt.Errorf("minio delete source folder %q: %w", srcKey, err)
	}

	return domain.NewDirectory(to.Path, to.Name)
}

// ensureMoveTarget checks that the destination parent folder exists and the destination itself does not.
func (r *ResourcesRepository) ensureMoveTarget(
	ctx context.Context,
	rootKey, dstKey string,
	to domain.Resource,
) error {
	if to.Path != "" {
		if err := r.ensureTargetFolderExists(ctx, rootKey+to.Path); err != nil {
			return err
		}
	}

	var (
		exists bool
		err    error
	)
	if to.IsDir() {
		exists, err = r.mc.FolderExists(ctx, dstKey)
	} else {
		exists, err = r.mc.ObjectExists(ctx, dstKey)
	}
	if err != nil {
		return fmt.Errorf("minio check destination %q: %w", dstKey, err)
	}
	if exists {
		return domain.ErrResourceAlreadyExists
	}

	return nil
}
