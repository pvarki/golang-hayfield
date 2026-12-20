package store

import (
	"context"
	"database/sql"
	"errors"
	"github.com/dustinkirkland/golang-petname"
	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pvarki/golang-limsakone/internal/job"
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

var ErrAlreadyActive = errors.New("deployment already active")

func Submit(ctx context.Context, db *sql.DB, owner, email string, b source.Build, expires time.Time, comment string, staging bool) error {
	if expires.IsZero() || email == "" || !b.Valid() {
		return errors.New("invalid build")
	}
	for range 32 {
		name := petname.Generate(2, "-")
		if !job.ValidPet(name) {
			continue
		}
		result, err := db.ExecContext(ctx, `INSERT INTO previews(owner_id,owner_email,source,revision,digest,expires_on,pet_name,dns_zone,comment,le_staging)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
 ON CONFLICT (owner_id,source) WHERE state <> 'Removed' AND source = 'main' DO NOTHING`, owner, email, b.Source, b.SHA, b.Digest, expires.UTC(), name, job.Zone, comment, staging)
		var conflict *pgconn.PgError
		if errors.As(err, &conflict) && conflict.Code == "23505" && conflict.ConstraintName == "previews_pet_name_key" {
			continue
		}
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err == nil && n == 0 {
			return ErrAlreadyActive
		}
		return err
	}
	return errors.New("unable to reserve preview name")
}
func Stop(ctx context.Context, db *sql.DB, actor, id string) error {
	_, e := db.ExecContext(ctx, "SELECT request_stop($1,$2)", actor, id)
	return e
}
