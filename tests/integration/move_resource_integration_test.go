package integration

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func sendMoveResourceRequest(
	t *testing.T,
	router http.Handler,
	from, to string,
	sessionCookie *http.Cookie,
) *httptest.ResponseRecorder {
	t.Helper()

	params := url.Values{}
	if from != "" {
		params.Set("from", from)
	}
	if to != "" {
		params.Set("to", to)
	}

	target := "/api/v1/resource/move"
	if encoded := params.Encode(); encoded != "" {
		target += "?" + encoded
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, target, http.NoBody)
	if sessionCookie != nil {
		req.AddCookie(sessionCookie)
	}

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	return rec
}

// TestMoveResource validates renaming and moving files and folders, as well as error codes.
func TestMoveResource(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	tc, err := NewTestContext(ctx)
	require.NoError(t, err, "failed to create test context")
	defer tc.Cleanup()

	require.NoError(t, tc.VerifyCleanState(ctx), "pre-test state verification failed")

	baseUsername := "testuser"
	username := prefixTestData(tc.testID, baseUsername)
	password := "testpass123"

	assertHTTPStatus(t, sendSignUpRequest(t, tc.router, buildSignUpRequest(username, password, password)), http.StatusCreated)
	signInResp := sendSignInRequest(t, tc.router, buildSignInRequest(username, password))
	assertHTTPStatus(t, signInResp, http.StatusOK)

	sessionCookie, err := extractSessionCookie(t, signInResp)
	require.NoError(t, err)

	user, err := getUserByUsername(ctx, tc.pgPool, tc.testID, baseUsername)
	require.NoError(t, err)
	rootPrefix := fmt.Sprintf("user-%s-files/", user.ID.String())

	assertHTTPStatus(t, sendCreateEmptyFolderRequest(t, tc.router, "folder1/", true, sessionCookie), http.StatusCreated)
	assertHTTPStatus(t, sendCreateEmptyFolderRequest(t, tc.router, "folder2/", true, sessionCookie), http.StatusCreated)
	assertHTTPStatus(t, sendUploadResourceRequest(t, tc.router, "folder1/", true, []uploadTestFileInput{
		{filename: "file.txt", content: "hello"},
		{filename: "other.txt", content: "other"},
		{filename: "sub/deep/nested.txt", content: "nested"},
	}, sessionCookie), http.StatusCreated)

	t.Run("rename file", func(t *testing.T) {
		resp := sendMoveResourceRequest(t, tc.router, "folder1/file.txt", "folder1/renamed file.txt", sessionCookie)
		assertHTTPStatus(t, resp, http.StatusOK)

		body := parseGetResourceResponse(t, resp)
		assert.Equal(t, "folder1/", body.Path)
		assert.Equal(t, "renamed file.txt", body.Name)
		assert.Equal(t, "FILE", body.Type)
		require.NotNil(t, body.Size)
		assert.Equal(t, int64(5), *body.Size)

		oldExists, err := tc.minioClient.ObjectExists(ctx, rootPrefix+"folder1/file.txt")
		require.NoError(t, err)
		assert.False(t, oldExists)
		assert.Equal(t, "hello", readMinIOObjectContent(t, ctx, tc, rootPrefix+"folder1/renamed file.txt"))
	})

	t.Run("move file", func(t *testing.T) {
		resp := sendMoveResourceRequest(t, tc.router, "folder1/renamed file.txt", "folder2/renamed file.txt", sessionCookie)
		assertHTTPStatus(t, resp, http.StatusOK)

		body := parseGetResourceResponse(t, resp)
		assert.Equal(t, "folder2/", body.Path)
		assert.Equal(t, "renamed file.txt", body.Name)

		oldExists, err := tc.minioClient.ObjectExists(ctx, rootPrefix+"folder1/renamed file.txt")
		require.NoError(t, err)
		assert.False(t, oldExists)
		assert.Equal(t, "hello", readMinIOObjectContent(t, ctx, tc, rootPrefix+"folder2/renamed file.txt"))
	})

	t.Run("move file to root", func(t *testing.T) {
		resp := sendMoveResourceRequest(t, tc.router, "folder1/other.txt", "other.txt", sessionCookie)
		assertHTTPStatus(t, resp, http.StatusOK)

		body := parseGetResourceResponse(t, resp)
		assert.Equal(t, "", body.Path)
		assert.Equal(t, "other.txt", body.Name)
	})

	t.Run("rename folder recursively", func(t *testing.T) {
		resp := sendMoveResourceRequest(t, tc.router, "folder1/sub/", "folder1/renamed/", sessionCookie)
		assertHTTPStatus(t, resp, http.StatusOK)

		body := parseGetResourceResponse(t, resp)
		assert.Equal(t, "folder1/", body.Path)
		assert.Equal(t, "renamed", body.Name)
		assert.Equal(t, "DIRECTORY", body.Type)
		assert.Nil(t, body.Size)

		oldExists, err := tc.minioClient.FolderExists(ctx, rootPrefix+"folder1/sub/")
		require.NoError(t, err)
		assert.False(t, oldExists)
		assert.Equal(t, "nested", readMinIOObjectContent(t, ctx, tc, rootPrefix+"folder1/renamed/deep/nested.txt"))
	})

	t.Run("move folder", func(t *testing.T) {
		resp := sendMoveResourceRequest(t, tc.router, "folder1/renamed/", "folder2/renamed/", sessionCookie)
		assertHTTPStatus(t, resp, http.StatusOK)

		body := parseGetResourceResponse(t, resp)
		assert.Equal(t, "folder2/", body.Path)
		assert.Equal(t, "renamed", body.Name)
		assert.Equal(t, "nested", readMinIOObjectContent(t, ctx, tc, rootPrefix+"folder2/renamed/deep/nested.txt"))
	})

	t.Run("conflict", func(t *testing.T) {
		assertHTTPStatus(t, sendMoveResourceRequest(t, tc.router, "folder1/", "folder2/", sessionCookie), http.StatusConflict)
		assertHTTPStatus(t, sendMoveResourceRequest(t, tc.router, "other.txt", "folder2/renamed file.txt", sessionCookie), http.StatusConflict)
	})

	t.Run("not found", func(t *testing.T) {
		assertHTTPStatus(t, sendMoveResourceRequest(t, tc.router, "missing.txt", "new.txt", sessionCookie), http.StatusNotFound)
		assertHTTPStatus(t, sendMoveResourceRequest(t, tc.router, "missing/", "new/", sessionCookie), http.StatusNotFound)
		assertHTTPStatus(t, sendMoveResourceRequest(t, tc.router, "other.txt", "missing/other.txt", sessionCookie), http.StatusNotFound)
	})

	t.Run("invalid path", func(t *testing.T) {
		assertHTTPStatus(t, sendMoveResourceRequest(t, tc.router, "", "new.txt", sessionCookie), http.StatusBadRequest)
		assertHTTPStatus(t, sendMoveResourceRequest(t, tc.router, "other.txt", "", sessionCookie), http.StatusBadRequest)
		assertHTTPStatus(t, sendMoveResourceRequest(t, tc.router, "../other.txt", "new.txt", sessionCookie), http.StatusBadRequest)
		assertHTTPStatus(t, sendMoveResourceRequest(t, tc.router, "other.txt", "folder/", sessionCookie), http.StatusBadRequest)
		assertHTTPStatus(t, sendMoveResourceRequest(t, tc.router, "folder2/", "folder2/inner/", sessionCookie), http.StatusBadRequest)
	})

	t.Run("unauthorized", func(t *testing.T) {
		assertHTTPStatus(t, sendMoveResourceRequest(t, tc.router, "other.txt", "new.txt", nil), http.StatusUnauthorized)
	})

	require.NoError(t, deleteAllUsers(ctx, tc.pgPool, tc.testID))
	require.NoError(t, deleteAllSessions(ctx, tc.redisClient, tc.testID))
}
