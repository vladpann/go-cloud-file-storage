package integration

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const maxTestZipEntryBytes = 10 << 20 // 10 MiB limit for gosec G110

func TestDownloadResource_FileSuccess(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	tc, err := NewTestContext(ctx)
	require.NoError(t, err, "failed to create test context")
	defer tc.Cleanup()

	cookie := downloadTestAuthCookie(t, tc, "download_file_user", "strongPass123!", "strongPass123!")

	downloadTestCreateFolder(t, tc, cookie, "docs/")
	downloadTestCreateFolder(t, tc, cookie, "docs/sub/")

	t.Run("root text file", func(t *testing.T) {
		payload := []byte("hello cloud storage")
		downloadTestUploadFile(t, tc, cookie, "", "readme.txt", payload)

		rec := downloadTestRequest(t, tc, cookie, "readme.txt")
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "application/octet-stream", rec.Header().Get("Content-Type"))
		assert.Contains(t, rec.Header().Get("Content-Disposition"), "readme.txt")
		assert.Equal(t, strconv.Itoa(len(payload)), rec.Header().Get("Content-Length"))
		assert.Equal(t, payload, rec.Body.Bytes())
	})

	t.Run("nested binary file with spaces", func(t *testing.T) {
		payload := []byte{0x00, 0xFF, 0x10, 0x20, 0x7F, 0x80}
		downloadTestUploadFile(t, tc, cookie, "docs/sub/", "my report.bin", payload)

		rec := downloadTestRequest(t, tc, cookie, "docs/sub/my report.bin")
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "application/octet-stream", rec.Header().Get("Content-Type"))
		assert.Contains(t, rec.Header().Get("Content-Disposition"), "my report.bin")
		assert.Equal(t, strconv.Itoa(len(payload)), rec.Header().Get("Content-Length"))
		assert.Equal(t, payload, rec.Body.Bytes())
	})

	t.Run("empty 0-byte file", func(t *testing.T) {
		downloadTestUploadFile(t, tc, cookie, "", "empty.txt", []byte{})

		rec := downloadTestRequest(t, tc, cookie, "empty.txt")
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "application/octet-stream", rec.Header().Get("Content-Type"))
		assert.Equal(t, "0", rec.Header().Get("Content-Length"))
		assert.Empty(t, rec.Body.Bytes())
	})
}

func TestDownloadResource_FolderSuccess(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	tc, err := NewTestContext(ctx)
	require.NoError(t, err, "failed to create test context")
	defer tc.Cleanup()

	cookie := downloadTestAuthCookie(t, tc, "download_folder_user", "strongPass123!", "strongPass123!")

	t.Run("folder with nested files and empty subfolder", func(t *testing.T) {
		downloadTestCreateFolder(t, tc, cookie, "archive/")
		downloadTestCreateFolder(t, tc, cookie, "archive/nested/")
		downloadTestCreateFolder(t, tc, cookie, "archive/empty-sub/")

		rootData := []byte("root file content")
		nestedData := []byte("nested file content")
		downloadTestUploadFile(t, tc, cookie, "archive/", "root.txt", rootData)
		downloadTestUploadFile(t, tc, cookie, "archive/nested/", "inner.txt", nestedData)

		rec := downloadTestRequest(t, tc, cookie, "archive/")
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "application/octet-stream", rec.Header().Get("Content-Type"))
		assert.Contains(t, rec.Header().Get("Content-Disposition"), "archive.zip")
		assert.Empty(t, rec.Header().Get("Content-Length"))

		entries := downloadTestReadZip(t, rec.Body.Bytes())
		require.Len(t, entries, 4)
		assert.Equal(t, rootData, entries["root.txt"])
		assert.Equal(t, nestedData, entries["nested/inner.txt"])

		nestedDirContent, hasNestedDir := entries["nested/"]
		assert.True(t, hasNestedDir)
		assert.Empty(t, nestedDirContent)

		emptyDirContent, hasEmptyDir := entries["empty-sub/"]
		assert.True(t, hasEmptyDir)
		assert.Empty(t, emptyDirContent)
	})

	t.Run("empty folder returns valid empty zip", func(t *testing.T) {
		downloadTestCreateFolder(t, tc, cookie, "empty-dir/")

		rec := downloadTestRequest(t, tc, cookie, "empty-dir/")
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "application/octet-stream", rec.Header().Get("Content-Type"))
		assert.Contains(t, rec.Header().Get("Content-Disposition"), "empty-dir.zip")

		entries := downloadTestReadZip(t, rec.Body.Bytes())
		assert.Empty(t, entries)
	})
}

func TestDownloadResource_FileAndFolderDifferentTypes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	tc, err := NewTestContext(ctx)
	require.NoError(t, err, "failed to create test context")
	defer tc.Cleanup()

	cookie := downloadTestAuthCookie(t, tc, "same_name_user", "strongPass123!", "strongPass123!")

	fileData := []byte("i am a file")
	innerData := []byte("i am inside folder")

	downloadTestUploadFile(t, tc, cookie, "", "item.txt", fileData)
	downloadTestCreateFolder(t, tc, cookie, "item/")
	downloadTestUploadFile(t, tc, cookie, "item/", "inside.txt", innerData)

	fileRec := downloadTestRequest(t, tc, cookie, "item.txt")
	require.Equal(t, http.StatusOK, fileRec.Code)
	assert.Equal(t, fileData, fileRec.Body.Bytes())

	dirRec := downloadTestRequest(t, tc, cookie, "item/")
	require.Equal(t, http.StatusOK, dirRec.Code)
	entries := downloadTestReadZip(t, dirRec.Body.Bytes())
	assert.Equal(t, map[string][]byte{
		"inside.txt": innerData,
	}, entries)
}

func TestDownloadResource_Errors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	tc, err := NewTestContext(ctx)
	require.NoError(t, err, "failed to create test context")
	defer tc.Cleanup()

	cookie := downloadTestAuthCookie(t, tc, "download_err_user", "strongPass123!", "strongPass123!")
	downloadTestUploadFile(t, tc, cookie, "", "existing.txt", []byte("data"))
	downloadTestCreateFolder(t, tc, cookie, "existing-dir/")

	t.Run("401 unauthorized without cookie", func(t *testing.T) {
		rec := downloadTestRequest(t, tc, nil, "existing.txt")
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	badPaths := []struct {
		name    string
		rawPath string
	}{
		{name: "empty path", rawPath: ""},
		{name: "root slash", rawPath: "/"},
		{name: "path traversal", rawPath: "../secret.txt"},
		{name: "double slash", rawPath: "existing-dir//file.txt"},
	}

	for _, tt := range badPaths {
		t.Run("400 "+tt.name, func(t *testing.T) {
			rec := downloadTestRequest(t, tc, cookie, tt.rawPath)
			assert.Equal(t, http.StatusBadRequest, rec.Code)
		})
	}

	notFoundPaths := []struct {
		name    string
		rawPath string
	}{
		{name: "missing file", rawPath: "missing.txt"},
		{name: "missing folder", rawPath: "missing-dir/"},
		{name: "existing file requested as folder", rawPath: "existing.txt/"},
		{name: "existing folder requested as file", rawPath: "existing-dir"},
	}

	for _, tt := range notFoundPaths {
		t.Run("404 "+tt.name, func(t *testing.T) {
			rec := downloadTestRequest(t, tc, cookie, tt.rawPath)
			assert.Equal(t, http.StatusNotFound, rec.Code)
		})
	}
}

func TestDownloadResource_UserIsolation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	tc, err := NewTestContext(ctx)
	require.NoError(t, err, "failed to create test context")
	defer tc.Cleanup()

	ownerCookie := downloadTestAuthCookie(t, tc, "owner_user", "strongPass123!", "strongPass123!")
	otherCookie := downloadTestAuthCookie(t, tc, "other_user", "strongPass123!", "strongPass123!")

	downloadTestUploadFile(t, tc, ownerCookie, "", "secret.txt", []byte("top secret"))

	rec := downloadTestRequest(t, tc, otherCookie, "secret.txt")
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func downloadTestRequest(
	t *testing.T,
	tc *TestContext,
	cookie *http.Cookie,
	rawPath string,
) *httptest.ResponseRecorder {
	t.Helper()

	target := "/api/v1/resource/download"
	if rawPath != "" {
		target += "?path=" + url.QueryEscape(rawPath)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)
	if cookie != nil {
		req.AddCookie(cookie)
	}

	rec := httptest.NewRecorder()
	tc.router.ServeHTTP(rec, req)
	return rec
}

func downloadTestReadZip(t *testing.T, body []byte) map[string][]byte {
	t.Helper()

	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	require.NoError(t, err)

	entries := make(map[string][]byte, len(zr.File))
	for _, f := range zr.File {
		rc, err := f.Open()
		require.NoError(t, err)

		data, err := io.ReadAll(io.LimitReader(rc, maxTestZipEntryBytes))
		require.NoError(t, err)
		require.NoError(t, rc.Close())

		entries[f.Name] = data
	}

	return entries
}

func downloadTestAuthCookie(
	t *testing.T,
	tc *TestContext,
	username string,
	password string,
	repeatPassword string,
) *http.Cookie {
	t.Helper()

	body, err := json.Marshal(map[string]string{
		"username":        username,
		"password":        password,
		"repeat_password": repeatPassword,
	})
	require.NoError(t, err)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/auth/sign-up", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	tc.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusCreated, rec.Code)

	cookies := rec.Result().Cookies()
	require.NotEmpty(t, cookies)
	return cookies[0]
}

func downloadTestCreateFolder(
	t *testing.T,
	tc *TestContext,
	cookie *http.Cookie,
	folderPath string,
) {
	t.Helper()

	target := "/api/v1/directory?path=" + url.QueryEscape(folderPath)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, target, http.NoBody)
	req.AddCookie(cookie)

	rec := httptest.NewRecorder()
	tc.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusCreated, rec.Code)
}

func downloadTestUploadFile(
	t *testing.T,
	tc *TestContext,
	cookie *http.Cookie,
	targetDir string,
	filename string,
	content []byte,
) {
	t.Helper()

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)

	part, err := writer.CreateFormFile("object", filename)
	require.NoError(t, err)

	_, err = part.Write(content)
	require.NoError(t, err)
	require.NoError(t, writer.Close())

	target := "/api/v1/resource?path=" + url.QueryEscape(targetDir)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, target, &buf)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.AddCookie(cookie)

	rec := httptest.NewRecorder()
	tc.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusCreated, rec.Code)
}
