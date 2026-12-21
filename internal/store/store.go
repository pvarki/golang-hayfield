package store

import (
	"context"
	"database/sql"
	"errors"
	"github.com/dustinkirkland/golang-petname"
	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pvarki/golang-hayfield/internal/job"
	"github.com/pvarki/golang-hayfield/internal/source"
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

func Submit(ctx context.Context, db *sql.DB, owner, email string, b source.Build, expires time.Time, comment string, staging bool, infra string) error {
	if expires.IsZero() || email == "" || !b.Valid() {
		return errors.New("invalid build")
	}
	for range 32 {
		name := petname.Generate(2, "-")
		if !job.ValidPet(name) {
			continue
		}
		_, err := db.ExecContext(ctx, `INSERT INTO previews(owner_id,owner_email,source,revision,digest,expires_on,pet_name,dns_zone,comment,le_staging,infra_pin)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,nullif($11,''))`, owner, email, b.Source, b.SHA, b.Digest, expires.UTC(), name, job.Zone, comment, staging, infra)
		var conflict *pgconn.PgError
		if errors.As(err, &conflict) && conflict.Code == "23505" && conflict.ConstraintName == "previews_pet_name_key" {
			continue
		}
		return err
	}
	return errors.New("unable to reserve preview name")
}
func Stop(ctx context.Context, db *sql.DB, actor, id string) error {
	_, e := db.ExecContext(ctx, "SELECT request_stop($1,$2)", actor, id)
	return e
}
