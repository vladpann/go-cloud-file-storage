package resources_repository_minio

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/vladpann/go-cloud-file-storage/internal/core/domain"
)

func (r *ResourcesRepository) SearchResources(
	ctx context.Context,
	userID uuid.UUID,
	query string,
) ([]domain.Resource, error) {
	ctx, span := tracer.Start(ctx, "ResourcesRepository.SearchResources")
	defer span.End()

	rootKey := userRootFolderKey(userID)

	span.SetAttributes(
		attribute.String("user.id", userID.String()),
		attribute.String("storage.system", "minio"),
		attribute.String("storage.operation", "ListObjects"),
		attribute.String("storage.bucket", r.mc.BucketName()),
	)

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	objects, err := r.mc.ListAllObjects(ctx, rootKey)
	if err != nil {
		err = fmt.Errorf("minio search resources %q: %w", rootKey, err)
		span.RecordError(err)
		span.SetStatus(codes.Error, "failed to list objects in MinIO")
		return nil, err
	}

	queryLower := strings.ToLower(query)
	results := make([]ResourceModel, 0)
	seen := make(map[string]struct{})

	for i := range objects {
		obj := &objects[i]
		rel := strings.TrimPrefix(obj.Key, rootKey)

		if err := appendMatchingResources(rel, obj.Size, queryLower, seen, &results); err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, "failed to parse resource from MinIO key")
			return nil, err
		}
	}

	span.SetStatus(codes.Ok, "resources searched in MinIO")

	resources := resourceDomainsFromModel(results)

	return resources, nil
}

func appendMatchingResources(
	rel string,
	size int64,
	queryLower string,
	seen map[string]struct{},
	results *[]ResourceModel,
) error {
	parentPath, name, resType, err := domain.ParseResourcePath(rel)
	if err != nil {
		return fmt.Errorf("parse key %q: %w", rel, err)
	}

	if parentPath != "" {
		if err := collectMissingParentDirs(parentPath, queryLower, seen, results); err != nil {
			return err
		}
	}

	if _, exists := seen[rel]; exists {
		return nil
	}
	seen[rel] = struct{}{}

	if !strings.Contains(strings.ToLower(name), queryLower) {
		return nil
	}

	var res domain.Resource
	if resType == domain.ResourceTypeDirectory {
		res, err = domain.NewDirectory(parentPath, name)
	} else {
		res, err = domain.NewFile(parentPath, name, size)
	}
	if err != nil {
		return err
	}

	*results = append(*results, resourceModelFromDomain(res))
	return nil
}

func collectMissingParentDirs(
	parentPath string,
	queryLower string,
	seen map[string]struct{},
	results *[]ResourceModel,
) error {
	trimmed := strings.TrimSuffix(parentPath, "/")
	parts := strings.Split(trimmed, "/")

	curParent := ""
	for _, dirName := range parts {
		dirKey := curParent + dirName + "/"
		if _, exists := seen[dirKey]; !exists {
			seen[dirKey] = struct{}{}
			if strings.Contains(strings.ToLower(dirName), queryLower) {
				dirRes, err := domain.NewDirectory(curParent, dirName)
				if err != nil {
					return err
				}
				*results = append(*results, resourceModelFromDomain(dirRes))
			}
		}
		curParent = dirKey
	}

	return nil
}
