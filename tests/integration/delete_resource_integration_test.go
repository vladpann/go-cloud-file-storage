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

func sendDeleteResourceRequest(
	t *testing.T,
	router http.Handler,
	rawPath string,
	includePathParam bool,
	sessionCookie *http.Cookie,
) *httptest.ResponseRecorder {
	t.Helper()

	target := "/api/v1/resource"
	if includePathParam {
		target += "?path=" + url.QueryEscape(rawPath)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodDelete, target, http.NoBody)
	if sessionCookie != nil {
		req.AddCookie(sessionCookie)
	}

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	return rec
}

// TestDeleteResource_SingleFile validates deleting a file (including spaces in filename) returns 204 without body.
func TestDeleteResource_SingleFile(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	tc, err := NewTestContext(ctx)
	require.NoError(t, err, "failed to create test context")
	defer tc.Cleanup()

	err = tc.VerifyCleanState(ctx)
	require.NoError(t, err, "pre-test state verification failed")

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

	assertHTTPStatus(t, sendCreateEmptyFolderRequest(t, tc.router, "folder0/", true, sessionCookie), http.StatusCreated)
	assertHTTPStatus(t, sendUploadResourceRequest(t, tc.router, "folder0/", true, []uploadTestFileInput{
		{fieldName: "object", filename: "Essential Grammar in Use.pdf", content: "pdf-bytes"},
		{fieldName: "object", filename: "keep.txt", content: "keep-bytes"},
	}, sessionCookie), http.StatusCreated)

	// Delete file with spaces in name
	resp := sendDeleteResourceRequest(t, tc.router, "folder0/Essential Grammar in Use.pdf", true, sessionCookie)
	assertHTTPStatus(t, resp, http.StatusNoContent)
	assert.Empty(t, resp.Body.Bytes(), "204 No Content response should have empty body")

	// Verify deleted file is gone and sibling remains
	rootPrefix := fmt.Sprintf("user-%s-files/", user.ID.String())
	deletedExists, err := tc.minioClient.ObjectExists(ctx, rootPrefix+"folder0/Essential Grammar in Use.pdf")
	require.NoError(t, err)
	assert.False(t, deletedExists)

	keepExists, err := tc.minioClient.ObjectExists(ctx, rootPrefix+"folder0/keep.txt")
	require.NoError(t, err)
	assert.True(t, keepExists)

	// Second delete returns 404 Not Found
	secondResp := sendDeleteResourceRequest(t, tc.router, "folder0/Essential Grammar in Use.pdf", true, sessionCookie)
	assertHTTPStatus(t, secondResp, http.StatusNotFound)

	require.NoError(t, deleteAllUsers(ctx, tc.pgPool, tc.testID))
	require.NoError(t, deleteAllSessions(ctx, tc.redisClient, tc.testID))
}

// TestDeleteResource_FolderRecursively validates recursive deletion of a non-empty folder and all nested objects.
func TestDeleteResource_FolderRecursively(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	tc, err := NewTestContext(ctx)
	require.NoError(t, err, "failed to create test context")
	defer tc.Cleanup()

	err = tc.VerifyCleanState(ctx)
	require.NoError(t, err, "pre-test state verification failed")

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

	assertHTTPStatus(t, sendCreateEmptyFolderRequest(t, tc.router, "folder1/", true, sessionCookie), http.StatusCreated)
	assertHTTPStatus(t, sendCreateEmptyFolderRequest(t, tc.router, "keep_folder/", true, sessionCookie), http.StatusCreated)

	assertHTTPStatus(t, sendUploadResourceRequest(t, tc.router, "folder1/", true, []uploadTestFileInput{
		{fieldName: "object", filename: "a.txt", content: "a"},
		{fieldName: "object", filename: "sub/deep/b.txt", content: "b"},
	}, sessionCookie), http.StatusCreated)

	assertHTTPStatus(t, sendUploadResourceRequest(t, tc.router, "keep_folder/", true, []uploadTestFileInput{
		{fieldName: "object", filename: "stay.txt", content: "stay"},
	}, sessionCookie), http.StatusCreated)

	// Delete folder1/ recursively
	resp := sendDeleteResourceRequest(t, tc.router, "folder1/", true, sessionCookie)
	assertHTTPStatus(t, resp, http.StatusNoContent)
	assert.Empty(t, resp.Body.Bytes())

	// Verify folder1 and all nested objects are gone
	rootPrefix := fmt.Sprintf("user-%s-files/", user.ID.String())
	folder1Exists, err := tc.minioClient.FolderExists(ctx, rootPrefix+"folder1/")
	require.NoError(t, err)
	assert.False(t, folder1Exists, "folder1 and all nested objects should be deleted")

	assertHTTPStatus(t, sendGetFolderContentRequest(t, tc.router, "folder1/", true, sessionCookie), http.StatusNotFound)
	assertHTTPStatus(t, sendGetFolderContentRequest(t, tc.router, "folder1/sub/", true, sessionCookie), http.StatusNotFound)

	// Verify unrelated folder stays intact
	stayExists, err := tc.minioClient.ObjectExists(ctx, rootPrefix+"keep_folder/stay.txt")
	require.NoError(t, err)
	assert.True(t, stayExists)

	require.NoError(t, deleteAllUsers(ctx, tc.pgPool, tc.testID))
	require.NoError(t, deleteAllSessions(ctx, tc.redisClient, tc.testID))
}

// TestDeleteResource_SameNameFileAndDirectory validates trailing slash distinguishes file from directory.
func TestDeleteResource_SameNameFileAndDirectory(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	tc, err := NewTestContext(ctx)
	require.NoError(t, err, "failed to create test context")
	defer tc.Cleanup()

	err = tc.VerifyCleanState(ctx)
	require.NoError(t, err, "pre-test state verification failed")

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

	// Create both file "item" and directory "item/"
	assertHTTPStatus(t, sendCreateEmptyFolderRequest(t, tc.router, "item/", true, sessionCookie), http.StatusCreated)
	assertHTTPStatus(t, sendUploadResourceRequest(t, tc.router, "", true, []uploadTestFileInput{
		{fieldName: "object", filename: "item", content: "file-content"},
	}, sessionCookie), http.StatusCreated)

	rootPrefix := fmt.Sprintf("user-%s-files/", user.ID.String())

	// Delete only the file "item"
	assertHTTPStatus(t, sendDeleteResourceRequest(t, tc.router, "item", true, sessionCookie), http.StatusNoContent)

	fileExists, err := tc.minioClient.ObjectExists(ctx, rootPrefix+"item")
	require.NoError(t, err)
	assert.False(t, fileExists)

	dirExists, err := tc.minioClient.FolderExists(ctx, rootPrefix+"item/")
	require.NoError(t, err)
	assert.True(t, dirExists, "directory item/ should still exist after deleting file item")

	// Now delete the directory "item/"
	assertHTTPStatus(t, sendDeleteResourceRequest(t, tc.router, "item/", true, sessionCookie), http.StatusNoContent)

	dirExists, err = tc.minioClient.FolderExists(ctx, rootPrefix+"item/")
	require.NoError(t, err)
	assert.False(t, dirExists)

	require.NoError(t, deleteAllUsers(ctx, tc.pgPool, tc.testID))
	require.NoError(t, deleteAllSessions(ctx, tc.redisClient, tc.testID))
}

// TestDeleteResource_NotFound validates 404 Not Found for missing files and folders.
func TestDeleteResource_NotFound(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	tc, err := NewTestContext(ctx)
	require.NoError(t, err, "failed to create test context")
	defer tc.Cleanup()

	err = tc.VerifyCleanState(ctx)
	require.NoError(t, err, "pre-test state verification failed")

	username := prefixTestData(tc.testID, "testuser")
	password := "testpass123"

	assertHTTPStatus(t, sendSignUpRequest(t, tc.router, buildSignUpRequest(username, password, password)), http.StatusCreated)
	signInResp := sendSignInRequest(t, tc.router, buildSignInRequest(username, password))
	assertHTTPStatus(t, signInResp, http.StatusOK)

	sessionCookie, err := extractSessionCookie(t, signInResp)
	require.NoError(t, err)

	assertHTTPStatus(t, sendUploadResourceRequest(t, tc.router, "", true, []uploadTestFileInput{
		{fieldName: "object", filename: "only-file.txt", content: "hi"},
	}, sessionCookie), http.StatusCreated)

	t.Run("missing file", func(t *testing.T) {
		resp := sendDeleteResourceRequest(t, tc.router, "missing.txt", true, sessionCookie)
		assertHTTPStatus(t, resp, http.StatusNotFound)
	})

	t.Run("missing folder", func(t *testing.T) {
		resp := sendDeleteResourceRequest(t, tc.router, "missing_dir/", true, sessionCookie)
		assertHTTPStatus(t, resp, http.StatusNotFound)
	})

	t.Run("trailing slash for existing file", func(t *testing.T) {
		resp := sendDeleteResourceRequest(t, tc.router, "only-file.txt/", true, sessionCookie)
		assertHTTPStatus(t, resp, http.StatusNotFound)
	})

	require.NoError(t, deleteAllUsers(ctx, tc.pgPool, tc.testID))
	require.NoError(t, deleteAllSessions(ctx, tc.redisClient, tc.testID))
}

// TestDeleteResource_InvalidPath validates 400 Bad Request for invalid or missing path parameters.
func TestDeleteResource_InvalidPath(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	tc, err := NewTestContext(ctx)
	require.NoError(t, err, "failed to create test context")
	defer tc.Cleanup()

	err = tc.VerifyCleanState(ctx)
	require.NoError(t, err, "pre-test state verification failed")

	username := prefixTestData(tc.testID, "testuser")
	password := "testpass123"

	assertHTTPStatus(t, sendSignUpRequest(t, tc.router, buildSignUpRequest(username, password, password)), http.StatusCreated)
	signInResp := sendSignInRequest(t, tc.router, buildSignInRequest(username, password))
	assertHTTPStatus(t, signInResp, http.StatusOK)

	sessionCookie, err := extractSessionCookie(t, signInResp)
	require.NoError(t, err)

	testCases := []struct {
		name             string
		rawPath          string
		includePathParam bool
	}{
		{name: "missing path query param", includePathParam: false},
		{name: "empty path", rawPath: "", includePathParam: true},
		{name: "root slash", rawPath: "/", includePathParam: true},
		{name: "leading slash", rawPath: "/file.txt", includePathParam: true},
		{name: "double slash", rawPath: "folder1//file.txt", includePathParam: true},
		{name: "path traversal root", rawPath: "../secret.txt", includePathParam: true},
		{name: "path traversal nested", rawPath: "folder1/../file.txt", includePathParam: true},
		{name: "dot segment", rawPath: "folder1/./file.txt", includePathParam: true},
	}

	for _, tcCase := range testCases {
		t.Run(tcCase.name, func(t *testing.T) {
			resp := sendDeleteResourceRequest(t, tc.router, tcCase.rawPath, tcCase.includePathParam, sessionCookie)
			assertHTTPStatus(t, resp, http.StatusBadRequest)
		})
	}

	require.NoError(t, deleteAllUsers(ctx, tc.pgPool, tc.testID))
	require.NoError(t, deleteAllSessions(ctx, tc.redisClient, tc.testID))
}

// TestDeleteResource_Unauthorized validates that unauthenticated requests return 401 Unauthorized.
func TestDeleteResource_Unauthorized(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	tc, err := NewTestContext(ctx)
	require.NoError(t, err, "failed to create test context")
	defer tc.Cleanup()

	err = tc.VerifyCleanState(ctx)
	require.NoError(t, err, "pre-test state verification failed")

	resp := sendDeleteResourceRequest(t, tc.router, "file.txt", true, nil)
	assertHTTPStatus(t, resp, http.StatusUnauthorized)
}

// TestDeleteResource_UserIsolation validates that a user cannot delete another user's files or folders.
func TestDeleteResource_UserIsolation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	tc, err := NewTestContext(ctx)
	require.NoError(t, err, "failed to create test context")
	defer tc.Cleanup()

	err = tc.VerifyCleanState(ctx)
	require.NoError(t, err, "pre-test state verification failed")

	password := "testpass123"

	user1Name := prefixTestData(tc.testID, "user1")
	assertHTTPStatus(t, sendSignUpRequest(t, tc.router, buildSignUpRequest(user1Name, password, password)), http.StatusCreated)
	signIn1 := sendSignInRequest(t, tc.router, buildSignInRequest(user1Name, password))
	assertHTTPStatus(t, signIn1, http.StatusOK)
	cookie1, err := extractSessionCookie(t, signIn1)
	require.NoError(t, err)

	user2Name := prefixTestData(tc.testID, "user2")
	assertHTTPStatus(t, sendSignUpRequest(t, tc.router, buildSignUpRequest(user2Name, password, password)), http.StatusCreated)
	signIn2 := sendSignInRequest(t, tc.router, buildSignInRequest(user2Name, password))
	assertHTTPStatus(t, signIn2, http.StatusOK)
	cookie2, err := extractSessionCookie(t, signIn2)
	require.NoError(t, err)

	assertHTTPStatus(t, sendCreateEmptyFolderRequest(t, tc.router, "secret_dir/", true, cookie1), http.StatusCreated)
	assertHTTPStatus(t, sendUploadResourceRequest(t, tc.router, "", true, []uploadTestFileInput{
		{fieldName: "object", filename: "secret.txt", content: "private"},
	}, cookie1), http.StatusCreated)

	// User 2 cannot delete User 1's resources
	assertHTTPStatus(t, sendDeleteResourceRequest(t, tc.router, "secret.txt", true, cookie2), http.StatusNotFound)
	assertHTTPStatus(t, sendDeleteResourceRequest(t, tc.router, "secret_dir/", true, cookie2), http.StatusNotFound)

	user1, err := getUserByUsername(ctx, tc.pgPool, tc.testID, "user1")
	require.NoError(t, err)
	rootPrefix := fmt.Sprintf("user-%s-files/", user1.ID.String())

	fileStillExists, err := tc.minioClient.ObjectExists(ctx, rootPrefix+"secret.txt")
	require.NoError(t, err)
	assert.True(t, fileStillExists)

	dirStillExists, err := tc.minioClient.FolderExists(ctx, rootPrefix+"secret_dir/")
	require.NoError(t, err)
	assert.True(t, dirStillExists)

	require.NoError(t, deleteAllUsers(ctx, tc.pgPool, tc.testID))
	require.NoError(t, deleteAllSessions(ctx, tc.redisClient, tc.testID))
}
