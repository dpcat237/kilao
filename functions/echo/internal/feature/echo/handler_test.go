package echo

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func newMux() *http.ServeMux {
	mux := http.NewServeMux()
	NewHandler().Register(mux)
	return mux
}

func TestHandleRoot_Get_ReturnsGreeting(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	newMux().ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	var body rootResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, "echo", body.Service)
	require.NotEmpty(t, body.Message)
}

func TestHandleEcho_Post_ReturnsCases(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		wantCode int
		wantEcho string
	}{
		{name: "happy path echoes message", body: `{"message":"ping"}`, wantCode: http.StatusOK, wantEcho: "ping"},
		{name: "edge: unicode message", body: `{"message":"héllo→世界"}`, wantCode: http.StatusOK, wantEcho: "héllo→世界"},
		{name: "error: empty message", body: `{"message":""}`, wantCode: http.StatusBadRequest},
		{name: "error: invalid json", body: `{not-json`, wantCode: http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/echo", strings.NewReader(tt.body))

			newMux().ServeHTTP(rec, req)

			require.Equal(t, tt.wantCode, rec.Code)
			if tt.wantCode == http.StatusOK {
				var body echoResponse
				require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
				require.Equal(t, tt.wantEcho, body.Echo)
			} else {
				require.Contains(t, rec.Body.String(), "error")
			}
		})
	}
}
