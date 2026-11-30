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

type searchResourceItemResponse struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Size *int64 `json:"size,omitempty"`
	Type string `json:"type"`
}

func sendSearchResourcesRequest(
	t *testing.T,
	router http.Handler,
	rawQuery string,
	includeQueryParam bool,
	sessionCookie *http.Cookie,
) *httptest.ResponseRecorder {
	t.Helper()

	target := "/api/v1/resource/search"
	if includeQueryParam {
		target += "?query=" + url.QueryEscape(rawQuery)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)
	if sessionCookie != nil {
		req.AddCookie(sessionCookie)
	}

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	return rec
}

func parseSearchResourcesResponse(t *testing.T, resp *httptest.ResponseRecorder) []searchResourceItemResponse {
	t.Helper()

	var items []searchResourceItemResponse
	err := json.Unmarshal(resp.Body.Bytes(), &items)
	require.NoError(t, err, "failed to unmarshal search resources response: %s", resp.Body.String())

	return items
}

// TestSearchResources_FilesAndDirectories validates case-insensitive search across files and directories by name.
func TestSearchResources_FilesAndDirectories(t *testing.T) {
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

	assertHTTPStatus(t, sendCreateEmptyFolderRequest(t, tc.router, "report_folder/", true, sessionCookie), http.StatusCreated)
	assertHTTPStatus(t, sendCreateEmptyFolderRequest(t, tc.router, "report_folder/sub_report/", true, sessionCookie), http.StatusCreated)
	assertHTTPStatus(t, sendCreateEmptyFolderRequest(t, tc.router, "other/", true, sessionCookie), http.StatusCreated)

	assertHTTPStatus(t, sendUploadResourceRequest(t, tc.router, "", true, []uploadTestFileInput{
		{fieldName: "object", filename: "report_2026.pdf", content: "1234567890"},
		{fieldName: "object", filename: "empty_report.txt", content: ""},
	}, sessionCookie), http.StatusCreated)

	assertHTTPStatus(t, sendUploadResourceRequest(t, tc.router, "report_folder/", true, []uploadTestFileInput{
		{fieldName: "object", filename: "Essential Grammar in Use.pdf", content: "pdf-data"},
	}, sessionCookie), http.StatusCreated)

	assertHTTPStatus(t, sendUploadResourceRequest(t, tc.router, "report_folder/sub_report/", true, []uploadTestFileInput{
		{fieldName: "object", filename: "final_Report.docx", content: "docx-1"},
	}, sessionCookie), http.StatusCreated)

	t.Run("case-insensitive match by name only (excludes non-matching files inside matching folder)", func(t *testing.T) {
		resp := sendSearchResourcesRequest(t, tc.router, "REPORT", true, sessionCookie)
		assertHTTPStatus(t, resp, http.StatusOK)

		items := parseSearchResourcesResponse(t, resp)
		require.Len(t, items, 5)

		byKey := make(map[string]searchResourceItemResponse, len(items))
		for _, item := range items {
			byKey[item.Path+item.Name] = item
		}

		assert.Equal(t, searchResourceItemResponse{Path: "", Name: "report_folder", Type: "DIRECTORY"}, byKey["report_folder"])
		assert.Equal(t, searchResourceItemResponse{Path: "report_folder/", Name: "sub_report", Type: "DIRECTORY"}, byKey["report_folder/sub_report"])

		pdfItem := byKey["report_2026.pdf"]
		assert.Equal(t, "FILE", pdfItem.Type)
		require.NotNil(t, pdfItem.Size)
		assert.Equal(t, int64(10), *pdfItem.Size)

		emptyItem := byKey["empty_report.txt"]
		assert.Equal(t, "FILE", emptyItem.Type)
		require.NotNil(t, emptyItem.Size)
		assert.Equal(t, int64(0), *emptyItem.Size)

		docxItem := byKey["report_folder/sub_report/final_Report.docx"]
		assert.Equal(t, "FILE", docxItem.Type)
		require.NotNil(t, docxItem.Size)
		assert.Equal(t, int64(6), *docxItem.Size)

		_, hasNonMatchingChild := byKey["report_folder/Essential Grammar in Use.pdf"]
		assert.False(t, hasNonMatchingChild, "file whose name does not match query must not appear")

		// Verify raw JSON omits "size" on DIRECTORY and includes "size": 0 on empty FILE
		var rawItems []map[string]any
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &rawItems))
		for _, raw := range rawItems {
			if raw["type"] == "DIRECTORY" {
				_, hasSize := raw["size"]
				assert.False(t, hasSize, "directory must not contain size field")
			}
			if raw["name"] == "empty_report.txt" {
				sizeVal, hasSize := raw["size"]
				assert.True(t, hasSize, "0-byte file must contain size field")
				assert.Equal(t, float64(0), sizeVal)
			}
		}
	})

	t.Run("search with spaces", func(t *testing.T) {
		resp := sendSearchResourcesRequest(t, tc.router, "grammar in use", true, sessionCookie)
		assertHTTPStatus(t, resp, http.StatusOK)

		items := parseSearchResourcesResponse(t, resp)
		require.Len(t, items, 1)
		assert.Equal(t, "report_folder/", items[0].Path)
		assert.Equal(t, "Essential Grammar in Use.pdf", items[0].Name)
		assert.Equal(t, "FILE", items[0].Type)
		require.NotNil(t, items[0].Size)
		assert.Equal(t, int64(8), *items[0].Size)
	})

	require.NoError(t, deleteAllUsers(ctx, tc.pgPool, tc.testID))
	require.NoError(t, deleteAllSessions(ctx, tc.redisClient, tc.testID))
}

// TestSearchResources_NoMatches validates that searching with no matches returns 200 OK and [].
func TestSearchResources_NoMatches(t *testing.T) {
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

	t.Run("empty storage", func(t *testing.T) {
		resp := sendSearchResourcesRequest(t, tc.router, "anything", true, sessionCookie)
		assertHTTPStatus(t, resp, http.StatusOK)
		assert.JSONEq(t, "[]", resp.Body.String())
	})

	assertHTTPStatus(t, sendUploadResourceRequest(t, tc.router, "", true, []uploadTestFileInput{
		{fieldName: "object", filename: "notes.txt", content: "abc"},
	}, sessionCookie), http.StatusCreated)

	t.Run("no matching resources", func(t *testing.T) {
		resp := sendSearchResourcesRequest(t, tc.router, "abracadabra", true, sessionCookie)
		assertHTTPStatus(t, resp, http.StatusOK)
		assert.JSONEq(t, "[]", resp.Body.String())
	})

	require.NoError(t, deleteAllUsers(ctx, tc.pgPool, tc.testID))
	require.NoError(t, deleteAllSessions(ctx, tc.redisClient, tc.testID))
}

// TestSearchResources_InvalidQuery validates 400 Bad Request for missing or blank search queries.
func TestSearchResources_InvalidQuery(t *testing.T) {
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
		name              string
		rawQuery          string
		includeQueryParam bool
	}{
		{name: "missing query param", includeQueryParam: false},
		{name: "empty query", rawQuery: "", includeQueryParam: true},
		{name: "whitespace only query", rawQuery: "   ", includeQueryParam: true},
	}

	for _, tcCase := range testCases {
		t.Run(tcCase.name, func(t *testing.T) {
			resp := sendSearchResourcesRequest(t, tc.router, tcCase.rawQuery, tcCase.includeQueryParam, sessionCookie)
			assertHTTPStatus(t, resp, http.StatusBadRequest)
		})
	}

	require.NoError(t, deleteAllUsers(ctx, tc.pgPool, tc.testID))
	require.NoError(t, deleteAllSessions(ctx, tc.redisClient, tc.testID))
}

// TestSearchResources_Unauthorized validates that unauthenticated requests return 401 Unauthorized.
func TestSearchResources_Unauthorized(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	tc, err := NewTestContext(ctx)
	require.NoError(t, err, "failed to create test context")
	defer tc.Cleanup()

	err = tc.VerifyCleanState(ctx)
	require.NoError(t, err, "pre-test state verification failed")

	resp := sendSearchResourcesRequest(t, tc.router, "test", true, nil)
	assertHTTPStatus(t, resp, http.StatusUnauthorized)
}

// TestSearchResources_UserIsolation validates that search does not return another user's resources.
func TestSearchResources_UserIsolation(t *testing.T) {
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
		{fieldName: "object", filename: "secret_file.txt", content: "private"},
	}, cookie1), http.StatusCreated)

	resp := sendSearchResourcesRequest(t, tc.router, "secret", true, cookie2)
	assertHTTPStatus(t, resp, http.StatusOK)
	assert.JSONEq(t, "[]", resp.Body.String())

	require.NoError(t, deleteAllUsers(ctx, tc.pgPool, tc.testID))
	require.NoError(t, deleteAllSessions(ctx, tc.redisClient, tc.testID))
}
