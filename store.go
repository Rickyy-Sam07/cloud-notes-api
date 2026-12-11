package main

import (
	"context"
	"database/sql"
	"time"
)

const pageSize = 100

type note struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type noteInput struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

type notePage struct {
	Notes      []note `json:"notes"`
	NextBefore int64  `json:"next_before,omitempty"`
}

type noteStats struct {
	Total       int64      `json:"total"`
	UpdatedWeek int64      `json:"updated_week"`
	LastUpdated *time.Time `json:"last_updated"`
}

type noteStore struct {
	db *sql.DB
}

func (s noteStore) createSchema(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS notes (
			id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
			title TEXT NOT NULL,
			body TEXT NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`)
	return err
}

const noteColumns = "id, title, body, created_at, updated_at"

func readNote(row interface{ Scan(...any) error }) (note, error) {
	var n note
	err := row.Scan(&n.ID, &n.Title, &n.Body, &n.CreatedAt, &n.UpdatedAt)
	return n, err
}

func (s noteStore) create(ctx context.Context, input noteInput) (note, error) {
	return readNote(s.db.QueryRowContext(ctx, `
		INSERT INTO notes (title, body) VALUES ($1, $2)
		RETURNING `+noteColumns, input.Title, input.Body))
}

func (s noteStore) list(ctx context.Context, before int64, limit int, search string) (notePage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+noteColumns+` FROM notes
		WHERE ($1::bigint = 0 OR id < $1)
		  AND ($3::text = '' OR strpos(lower(title), lower($3)) > 0 OR strpos(lower(body), lower($3)) > 0)
		ORDER BY id DESC LIMIT $2`, before, limit+1, search)
	if err != nil {
		return notePage{}, err
	}
	defer rows.Close()

	page := notePage{Notes: make([]note, 0)}
	for rows.Next() {
		n, err := readNote(rows)
		if err != nil {
			return notePage{}, err
		}
		page.Notes = append(page.Notes, n)
	}
	if err := rows.Err(); err != nil {
		return notePage{}, err
	}
	if len(page.Notes) > limit {
		page.Notes = page.Notes[:limit]
		page.NextBefore = page.Notes[limit-1].ID
	}
	return page, nil
}

func (s noteStore) stats(ctx context.Context) (noteStats, error) {
	var stats noteStats
	err := s.db.QueryRowContext(ctx, `
		SELECT count(*), count(*) FILTER (WHERE updated_at >= now() - interval '7 days'), max(updated_at)
		FROM notes`).Scan(&stats.Total, &stats.UpdatedWeek, &stats.LastUpdated)
	return stats, err
}

func (s noteStore) get(ctx context.Context, id int64) (note, error) {
	return readNote(s.db.QueryRowContext(ctx, "SELECT "+noteColumns+" FROM notes WHERE id = $1", id))
}

func (s noteStore) update(ctx context.Context, id int64, input noteInput, version *time.Time) (note, error) {
	return readNote(s.db.QueryRowContext(ctx, `
		UPDATE notes
		SET title = $2, body = $3, updated_at = greatest(now(), updated_at + interval '1 microsecond')
		WHERE id = $1 AND ($4::timestamptz IS NULL OR updated_at = $4)
		RETURNING `+noteColumns, id, input.Title, input.Body, version))
}

func (s noteStore) delete(ctx context.Context, id int64, version *time.Time) error {
	var deleted int64
	return s.db.QueryRowContext(ctx, `
		DELETE FROM notes WHERE id = $1 AND ($2::timestamptz IS NULL OR updated_at = $2)
		RETURNING id`, id, version).Scan(&deleted)
}
