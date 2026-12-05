package resources_repository_minio

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"

	"github.com/vladpann/go-cloud-file-storage/internal/core/domain"
	pkg_minio "github.com/vladpann/go-cloud-file-storage/pkg/minio"
)

func (r *ResourcesRepository) DownloadFile(
	ctx context.Context,
	userID uuid.UUID,
	file domain.Resource,
) (*domain.ResourceContent, error) {
	objectKey := userRootFolderKey(userID) + file.FullPath()

	obj, info, err := r.mc.GetObject(ctx, objectKey)
	if err != nil {
		if errors.Is(err, pkg_minio.ErrNotFound) {
			return nil, domain.ErrResourceNotFound
		}
		return nil, fmt.Errorf("get file from minio: %w", err)
	}

	size := info.Size
	return &domain.ResourceContent{
		Name:    file.Name,
		Size:    &size,
		Content: obj,
	}, nil
}

func (r *ResourcesRepository) DownloadFolder(
	ctx context.Context,
	userID uuid.UUID,
	folder domain.Resource,
) (*domain.ResourceContent, error) {
	folderKey := userRootFolderKey(userID) + folder.FullPath()

	exists, err := r.mc.FolderExists(ctx, folderKey)
	if err != nil {
		return nil, fmt.Errorf("check folder exists: %w", err)
	}
	if !exists {
		return nil, domain.ErrResourceNotFound
	}

	objects, err := r.mc.ListAllObjects(ctx, folderKey)
	if err != nil {
		return nil, fmt.Errorf("list folder objects: %w", err)
	}

	pr, pw := io.Pipe()
	go r.writeZipStream(ctx, pw, folderKey, objects)

	return &domain.ResourceContent{
		Name:    folder.Name + ".zip",
		Size:    nil,
		Content: pr,
	}, nil
}

func (r *ResourcesRepository) writeZipStream(
	ctx context.Context,
	pw *io.PipeWriter,
	folderKey string,
	objects []minio.ObjectInfo,
) {
	zw := zip.NewWriter(pw)

	if err := r.writeZipEntries(ctx, zw, folderKey, objects); err != nil {
		if closeZipErr := zw.Close(); closeZipErr != nil {
			err = errors.Join(err, closeZipErr)
		}
		if closePipeErr := pw.CloseWithError(err); closePipeErr != nil {
			return
		}
		return
	}

	if err := zw.Close(); err != nil {
		if closePipeErr := pw.CloseWithError(err); closePipeErr != nil {
			return
		}
		return
	}

	if err := pw.Close(); err != nil {
		return
	}
}

func (r *ResourcesRepository) writeZipEntries(
	ctx context.Context,
	zw *zip.Writer,
	folderKey string,
	objects []minio.ObjectInfo,
) error {
	for i := range objects {
		if err := ctx.Err(); err != nil {
			return err
		}

		obj := &objects[i]
		relPath := strings.TrimPrefix(obj.Key, folderKey)
		if relPath == "" {
			continue
		}

		if strings.HasSuffix(obj.Key, "/") {
			if err := addZipDir(zw, relPath, obj.LastModified); err != nil {
				return err
			}
			continue
		}

		if err := r.addZipFile(ctx, zw, obj.Key, relPath, obj.LastModified); err != nil {
			return err
		}
	}

	return nil
}

func addZipDir(zw *zip.Writer, relPath string, modified time.Time) error {
	header := &zip.FileHeader{
		Name:     relPath,
		Method:   zip.Store,
		Modified: modified,
	}
	if _, err := zw.CreateHeader(header); err != nil {
		return fmt.Errorf("create zip dir entry %s: %w", relPath, err)
	}
	return nil
}

func (r *ResourcesRepository) addZipFile(
	ctx context.Context,
	zw *zip.Writer,
	objectKey string,
	relPath string,
	modified time.Time,
) (err error) {
	src, _, err := r.mc.GetObject(ctx, objectKey)
	if err != nil {
		return fmt.Errorf("get object %s: %w", objectKey, err)
	}
	defer func() {
		if closeErr := src.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("close object %s: %w", objectKey, closeErr)
		}
	}()

	header := &zip.FileHeader{
		Name:     relPath,
		Method:   zip.Deflate,
		Modified: modified,
	}
	dst, err := zw.CreateHeader(header)
	if err != nil {
		return fmt.Errorf("create zip file entry %s: %w", relPath, err)
	}

	if _, err := io.Copy(dst, src); err != nil {
		return fmt.Errorf("copy object %s to zip: %w", objectKey, err)
	}

	return nil
}
