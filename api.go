package main

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type notesAPI struct {
	store noteStore
	key   string
}

func (a notesAPI) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", dashboardAsset("text/html; charset=utf-8", dashboardHTML))
	mux.HandleFunc("GET /dashboard.css", dashboardAsset("text/css; charset=utf-8", dashboardCSS))
	mux.HandleFunc("GET /dashboard.js", dashboardAsset("text/javascript; charset=utf-8", dashboardJS))
	mux.HandleFunc("GET /healthz", a.health)
	mux.HandleFunc("GET /notes", a.list)
	mux.HandleFunc("GET /notes/stats", a.stats)
	mux.HandleFunc("POST /notes", a.create)
	mux.HandleFunc("GET /notes/{id}", a.get)
	mux.HandleFunc("PUT /notes/{id}", a.update)
	mux.HandleFunc("DELETE /notes/{id}", a.delete)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		switch r.URL.Path {
		case "/", "/dashboard.css", "/dashboard.js", "/healthz":
		default:
			scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
			if !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare([]byte(token), []byte(a.key)) != 1 {
				w.Header().Set("WWW-Authenticate", `Bearer realm="cloud-notes"`)
				writeError(w, http.StatusUnauthorized, "A valid API key is required.")
				return
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		mux.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (a notesAPI) health(w http.ResponseWriter, r *http.Request) {
	if err := a.store.db.PingContext(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "Database unavailable.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (a notesAPI) list(w http.ResponseWriter, r *http.Request) {
	var before int64
	if raw := r.URL.Query().Get("before"); raw != "" {
		var err error
		before, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || before < 1 {
			writeError(w, http.StatusBadRequest, "The before cursor must be a positive note ID.")
			return
		}
	}
	limit := pageSize
	if raw := r.URL.Query().Get("limit"); raw != "" {
		var err error
		limit, err = strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > pageSize {
			writeError(w, http.StatusBadRequest, "The limit must be between 1 and 100.")
			return
		}
	}
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	if utf8.RuneCountInString(search) > 200 || strings.ContainsRune(search, 0) {
		writeError(w, http.StatusBadRequest, "Search must be at most 200 characters and contain no null characters.")
		return
	}
	page, err := a.store.list(r.Context(), before, limit, search)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (a notesAPI) stats(w http.ResponseWriter, r *http.Request) {
	stats, err := a.store.stats(r.Context())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (a notesAPI) create(w http.ResponseWriter, r *http.Request) {
	input, ok := readInput(w, r)
	if !ok {
		return
	}
	n, err := a.store.create(r.Context(), input)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	w.Header().Set("Location", "/notes/"+strconv.FormatInt(n.ID, 10))
	writeNote(w, http.StatusCreated, n)
}

func (a notesAPI) get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	n, err := a.store.get(r.Context(), id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeNote(w, http.StatusOK, n)
}

func (a notesAPI) update(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	version, ok := noteVersion(w, r)
	if !ok {
		return
	}
	input, ok := readInput(w, r)
	if !ok {
		return
	}
	n, err := a.store.update(r.Context(), id, input, version)
	if err != nil {
		writeMutationError(w, err, version)
		return
	}
	writeNote(w, http.StatusOK, n)
}

func (a notesAPI) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	version, ok := noteVersion(w, r)
	if !ok {
		return
	}
	if err := a.store.delete(r.Context(), id, version); err != nil {
		writeMutationError(w, err, version)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func noteVersion(w http.ResponseWriter, r *http.Request) (*time.Time, bool) {
	tag := r.Header.Get("If-Match")
	if tag == "" {
		return nil, true
	}
	value, err := strconv.Unquote(tag)
	if err == nil {
		version, err := time.Parse(time.RFC3339Nano, value)
		if err == nil {
			return &version, true
		}
	}
	writeError(w, http.StatusBadRequest, "Send the note's ETag in the If-Match header.")
	return nil, false
}

func writeNote(w http.ResponseWriter, status int, n note) {
	w.Header().Set("ETag", strconv.Quote(n.UpdatedAt.Format(time.RFC3339Nano)))
	writeJSON(w, status, n)
}

func writeMutationError(w http.ResponseWriter, err error, version *time.Time) {
	if version != nil && errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusPreconditionFailed, "This note changed or was deleted. Reopen it to get the latest version.")
		return
	}
	writeStoreError(w, err)
}

func parseID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "The note ID must be a positive integer.")
		return 0, false
	}
	return id, true
}

func readInput(w http.ResponseWriter, r *http.Request) (noteInput, bool) {
	var input noteInput
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeInputError(w, err)
		return noteInput{}, false
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		writeInputError(w, err)
		return noteInput{}, false
	}
	input.Title = strings.TrimSpace(input.Title)
	if input.Title == "" || utf8.RuneCountInString(input.Title) > 200 || utf8.RuneCountInString(input.Body) > 10000 {
		writeError(w, http.StatusBadRequest, "Provide a title of 1 to 200 characters and a body of at most 10,000 characters.")
		return noteInput{}, false
	}
	if strings.ContainsRune(input.Title, 0) || strings.ContainsRune(input.Body, 0) {
		writeError(w, http.StatusBadRequest, "Notes cannot contain null characters.")
		return noteInput{}, false
	}
	return input, true
}

func writeInputError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, "The request body is too large.")
		return
	}
	writeError(w, http.StatusBadRequest, "Send one JSON object containing title and body fields.")
}

func writeStoreError(w http.ResponseWriter, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "Note not found.")
		return
	}
	slog.Error("Notes database operation failed", "error", err)
	writeError(w, http.StatusInternalServerError, "The notes operation failed.")
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Warn("Could not write response", "error", err)
	}
}
