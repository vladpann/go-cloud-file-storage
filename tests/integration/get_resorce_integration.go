package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type resourceInfoTestResponse struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Size *int64 `json:"size,omitempty"`
	Type string `json:"type"`
}

func sendGetResourceRequest(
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

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)
	if sessionCookie != nil {
		req.AddCookie(sessionCookie)
	}

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	return rec
}

func parseGetResourceResponse(t *testing.T, resp *httptest.ResponseRecorder) resourceInfoTestResponse {
	t.Helper()

	var body resourceInfoTestResponse
	err := json.Unmarshal(resp.Body.Bytes(), &body)
	require.NoError(t, err, "failed to unmarshal get resource response: %s", resp.Body.String())

	return body
}

// TestGetResource_File validates retrieving metadata for regular, 0-byte, and nested files with spaces.
func TestGetResource_File(t *testing.T) {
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

	assertHTTPStatus(t, sendCreateEmptyFolderRequest(t, tc.router, "folder1/", true, sessionCookie), http.StatusCreated)
	assertHTTPStatus(t, sendCreateEmptyFolderRequest(t, tc.router, "folder1/folder2/", true, sessionCookie), http.StatusCreated)

	assertHTTPStatus(t, sendUploadResourceRequest(t, tc.router, "", true, []uploadTestFileInput{
		{fieldName: "object", filename: "hello.txt", content: "hello world"},
		{fieldName: "object", filename: "empty.txt", content: ""},
	}, sessionCookie), http.StatusCreated)

	assertHTTPStatus(t, sendUploadResourceRequest(t, tc.router, "folder1/folder2/", true, []uploadTestFileInput{
		{fieldName: "object", filename: "Essential Grammar in Use.pdf", content: "pdf-data"},
	}, sessionCookie), http.StatusCreated)

	t.Run("root file", func(t *testing.T) {
		resp := sendGetResourceRequest(t, tc.router, "hello.txt", true, sessionCookie)
		assertHTTPStatus(t, resp, http.StatusOK)

		body := parseGetResourceResponse(t, resp)
		assert.Equal(t, "", body.Path)
		assert.Equal(t, "hello.txt", body.Name)
		assert.Equal(t, "FILE", body.Type)
		require.NotNil(t, body.Size)
		assert.Equal(t, int64(11), *body.Size)
	})

	t.Run("empty 0-byte file includes size 0", func(t *testing.T) {
		resp := sendGetResourceRequest(t, tc.router, "empty.txt", true, sessionCookie)
		assertHTTPStatus(t, resp, http.StatusOK)

		body := parseGetResourceResponse(t, resp)
		assert.Equal(t, "FILE", body.Type)
		require.NotNil(t, body.Size)
		assert.Equal(t, int64(0), *body.Size)

		var rawMap map[string]any
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &rawMap))
		sizeVal, hasSize := rawMap["size"]
		assert.True(t, hasSize, "0-byte file response must contain size field")
		assert.Equal(t, float64(0), sizeVal)
	})

	t.Run("nested file with spaces", func(t *testing.T) {
		resp := sendGetResourceRequest(t, tc.router, "folder1/folder2/Essential Grammar in Use.pdf", true, sessionCookie)
		assertHTTPStatus(t, resp, http.StatusOK)

		body := parseGetResourceResponse(t, resp)
		assert.Equal(t, "folder1/folder2/", body.Path)
		assert.Equal(t, "Essential Grammar in Use.pdf", body.Name)
		assert.Equal(t, "FILE", body.Type)
		require.NotNil(t, body.Size)
		assert.Equal(t, int64(8), *body.Size)
	})

	require.NoError(t, deleteAllUsers(ctx, tc.pgPool, tc.testID))
	require.NoError(t, deleteAllSessions(ctx, tc.redisClient, tc.testID))
}

// TestGetResource_Directory validates retrieving metadata for root and nested directories without size field.
func TestGetResource_Directory(t *testing.T) {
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

	assertHTTPStatus(t, sendCreateEmptyFolderRequest(t, tc.router, "folder1/", true, sessionCookie), http.StatusCreated)
	assertHTTPStatus(t, sendCreateEmptyFolderRequest(t, tc.router, "folder1/folder2/", true, sessionCookie), http.StatusCreated)

	t.Run("root directory", func(t *testing.T) {
		resp := sendGetResourceRequest(t, tc.router, "folder1/", true, sessionCookie)
		assertHTTPStatus(t, resp, http.StatusOK)

		body := parseGetResourceResponse(t, resp)
		assert.Equal(t, "", body.Path)
		assert.Equal(t, "folder1", body.Name)
		assert.Equal(t, "DIRECTORY", body.Type)
		assert.Nil(t, body.Size)

		var rawMap map[string]any
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &rawMap))
		_, hasSize := rawMap["size"]
		assert.False(t, hasSize, "directory response must omit size field")
	})

	t.Run("nested directory", func(t *testing.T) {
		resp := sendGetResourceRequest(t, tc.router, "folder1/folder2/", true, sessionCookie)
		assertHTTPStatus(t, resp, http.StatusOK)

		body := parseGetResourceResponse(t, resp)
		assert.Equal(t, "folder1/", body.Path)
		assert.Equal(t, "folder2", body.Name)
		assert.Equal(t, "DIRECTORY", body.Type)
		assert.Nil(t, body.Size)
	})

	require.NoError(t, deleteAllUsers(ctx, tc.pgPool, tc.testID))
	require.NoError(t, deleteAllSessions(ctx, tc.redisClient, tc.testID))
}

// TestGetResource_SameNameFileAndDirectory validates trailing slash distinguishes file and folder with identical names.
func TestGetResource_SameNameFileAndDirectory(t *testing.T) {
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

	assertHTTPStatus(t, sendCreateEmptyFolderRequest(t, tc.router, "item/", true, sessionCookie), http.StatusCreated)
	assertHTTPStatus(t, sendUploadResourceRequest(t, tc.router, "", true, []uploadTestFileInput{
		{fieldName: "object", filename: "item", content: "1234567"},
	}, sessionCookie), http.StatusCreated)

	fileResp := sendGetResourceRequest(t, tc.router, "item", true, sessionCookie)
	assertHTTPStatus(t, fileResp, http.StatusOK)
	fileBody := parseGetResourceResponse(t, fileResp)
	assert.Equal(t, "FILE", fileBody.Type)
	require.NotNil(t, fileBody.Size)
	assert.Equal(t, int64(7), *fileBody.Size)

	dirResp := sendGetResourceRequest(t, tc.router, "item/", true, sessionCookie)
	assertHTTPStatus(t, dirResp, http.StatusOK)
	dirBody := parseGetResourceResponse(t, dirResp)
	assert.Equal(t, "DIRECTORY", dirBody.Type)
	assert.Nil(t, dirBody.Size)

	require.NoError(t, deleteAllUsers(ctx, tc.pgPool, tc.testID))
	require.NoError(t, deleteAllSessions(ctx, tc.redisClient, tc.testID))
}

// TestGetResource_NotFound validates 404 Not Found for missing files, folders, and type mismatches.
func TestGetResource_NotFound(t *testing.T) {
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

	assertHTTPStatus(t, sendCreateEmptyFolderRequest(t, tc.router, "only-dir/", true, sessionCookie), http.StatusCreated)
	assertHTTPStatus(t, sendUploadResourceRequest(t, tc.router, "", true, []uploadTestFileInput{
		{fieldName: "object", filename: "only-file.txt", content: "hi"},
	}, sessionCookie), http.StatusCreated)

	t.Run("missing file", func(t *testing.T) {
		resp := sendGetResourceRequest(t, tc.router, "missing.txt", true, sessionCookie)
		assertHTTPStatus(t, resp, http.StatusNotFound)
	})

	t.Run("missing folder", func(t *testing.T) {
		resp := sendGetResourceRequest(t, tc.router, "missing_dir/", true, sessionCookie)
		assertHTTPStatus(t, resp, http.StatusNotFound)
	})

	t.Run("file queried as directory", func(t *testing.T) {
		resp := sendGetResourceRequest(t, tc.router, "only-file.txt/", true, sessionCookie)
		assertHTTPStatus(t, resp, http.StatusNotFound)
	})

	t.Run("directory queried as file", func(t *testing.T) {
		resp := sendGetResourceRequest(t, tc.router, "only-dir", true, sessionCookie)
		assertHTTPStatus(t, resp, http.StatusNotFound)
	})

	require.NoError(t, deleteAllUsers(ctx, tc.pgPool, tc.testID))
	require.NoError(t, deleteAllSessions(ctx, tc.redisClient, tc.testID))
}

// TestGetResource_InvalidPath validates 400 Bad Request for invalid or missing path parameters.
func TestGetResource_InvalidPath(t *testing.T) {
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
			resp := sendGetResourceRequest(t, tc.router, tcCase.rawPath, tcCase.includePathParam, sessionCookie)
			assertHTTPStatus(t, resp, http.StatusBadRequest)
		})
	}

	require.NoError(t, deleteAllUsers(ctx, tc.pgPool, tc.testID))
	require.NoError(t, deleteAllSessions(ctx, tc.redisClient, tc.testID))
}

// TestGetResource_Unauthorized validates that unauthenticated requests return 401 Unauthorized.
func TestGetResource_Unauthorized(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	tc, err := NewTestContext(ctx)
	require.NoError(t, err, "failed to create test context")
	defer tc.Cleanup()

	err = tc.VerifyCleanState(ctx)
	require.NoError(t, err, "pre-test state verification failed")

	resp := sendGetResourceRequest(t, tc.router, "file.txt", true, nil)
	assertHTTPStatus(t, resp, http.StatusUnauthorized)
}

// TestGetResource_UserIsolation validates that a user cannot get info about another user's resources.
func TestGetResource_UserIsolation(t *testing.T) {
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

	assertHTTPStatus(t, sendGetResourceRequest(t, tc.router, "secret.txt", true, cookie2), http.StatusNotFound)
	assertHTTPStatus(t, sendGetResourceRequest(t, tc.router, "secret_dir/", true, cookie2), http.StatusNotFound)

	require.NoError(t, deleteAllUsers(ctx, tc.pgPool, tc.testID))
	require.NoError(t, deleteAllSessions(ctx, tc.redisClient, tc.testID))
}
