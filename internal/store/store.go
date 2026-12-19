package store

import (
	"context"
	"database/sql"
	"errors"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pvarki/golang-limsakone/internal/source"
	"os"
)

func Open() (*sql.DB, error) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return nil, errors.New("DATABASE_URL is required")
	}
	db, e := sql.Open("pgx", url)
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(8)
	return db, db.Ping()
}
func Submit(ctx context.Context, db *sql.DB, owner string, b source.Build) error {
	if !b.Valid() {
		return errors.New("invalid build")
	}
	_, e := db.ExecContext(ctx, "INSERT INTO previews(owner_id,source,revision,digest) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING", owner, b.Source, b.SHA, b.Digest)
	return e
}
func Stop(ctx context.Context, db *sql.DB, owner, id string) error {
	_, e := db.ExecContext(ctx, "SELECT request_stop($1,$2)", owner, id)
	return e
}
