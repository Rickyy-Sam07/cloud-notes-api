package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNotesRejectInvalidRequestsBeforeStorage(t *testing.T) {
	const key = "local-test-key-123"
	handler := notesAPI{key: key}.handler()
	tests := []struct {
		name   string
		method string
		path   string
		token  string
		body   string
		status int
	}{
		{"missing key", http.MethodGet, "/notes", "", "", http.StatusUnauthorized},
		{"wrong key", http.MethodDelete, "/notes/1", "wrong", "", http.StatusUnauthorized},
		{"private stats", http.MethodGet, "/notes/stats", "", "", http.StatusUnauthorized},
		{"invalid ID", http.MethodGet, "/notes/zero", key, "", http.StatusBadRequest},
		{"invalid cursor", http.MethodGet, "/notes?before=-1", key, "", http.StatusBadRequest},
		{"invalid limit", http.MethodGet, "/notes?limit=101", key, "", http.StatusBadRequest},
		{"invalid search", http.MethodGet, "/notes?q=%00", key, "", http.StatusBadRequest},
		{"empty title", http.MethodPost, "/notes", key, `{"title":" "}`, http.StatusBadRequest},
		{"unknown field", http.MethodPost, "/notes", key, `{"title":"Test","extra":1}`, http.StatusBadRequest},
		{"trailing object", http.MethodPut, "/notes/1", key, `{"title":"Test"}{}`, http.StatusBadRequest},
		{"oversized body", http.MethodPost, "/notes", key, `{"title":"` + strings.Repeat("a", 129<<10) + `"}`, http.StatusRequestEntityTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			if tt.token != "" {
				request.Header.Set("Authorization", "Bearer "+tt.token)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != tt.status {
				t.Errorf("status = %d, want %d", response.Code, tt.status)
			}
			if response.Header().Get("Content-Type") != "application/json" {
				t.Error("the API should return errors as JSON")
			}
		})
	}
}

func TestDashboardAssetsArePublic(t *testing.T) {
	handler := notesAPI{key: "local-test-key-123"}.handler()
	for path, contentType := range map[string]string{
		"/":              "text/html; charset=utf-8",
		"/dashboard.css": "text/css; charset=utf-8",
		"/dashboard.js":  "text/javascript; charset=utf-8",
	} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK || response.Header().Get("Content-Type") != contentType || response.Body.Len() == 0 {
			t.Errorf("asset %s returned status %d and content type %q", path, response.Code, response.Header().Get("Content-Type"))
		}
		if policy := response.Header().Get("Content-Security-Policy"); !strings.Contains(policy, "connect-src 'self'") {
			t.Errorf("asset %s is missing its same-origin content policy", path)
		}
	}
}

func TestNoteWriteRejectsInvalidETag(t *testing.T) {
	const key = "local-test-key-123"
	request := httptest.NewRequest(http.MethodDelete, "/notes/1", nil)
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("If-Match", "not-an-etag")
	response := httptest.NewRecorder()
	notesAPI{key: key}.handler().ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", response.Code, http.StatusBadRequest)
	}
}
