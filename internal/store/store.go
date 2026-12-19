package store

import (
	"context"
	"database/sql"
	"errors"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pvarki/golang-limsakone/internal/source"
	"os"
	"time"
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
func Submit(ctx context.Context, db *sql.DB, owner, email string, b source.Build, expires time.Time) error {
	if expires.IsZero() || email == "" || !b.Valid() {
		return errors.New("invalid build")
	}
	_, e := db.ExecContext(ctx, "INSERT INTO previews(owner_id,owner_email,source,revision,digest,expires_on) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING", owner, email, b.Source, b.SHA, b.Digest, expires.UTC())
	return e
}
func Stop(ctx context.Context, db *sql.DB, actor, id string) error {
	_, e := db.ExecContext(ctx, "SELECT request_stop($1,$2)", actor, id)
	return e
}
