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
		{"invalid ID", http.MethodGet, "/notes/zero", key, "", http.StatusBadRequest},
		{"invalid cursor", http.MethodGet, "/notes?before=-1", key, "", http.StatusBadRequest},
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
