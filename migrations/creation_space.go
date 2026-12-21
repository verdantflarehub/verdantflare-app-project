package migrations

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed 0008_creation_space.sql
var creationSQL string

func creationDigest() string {
	sum := sha256.Sum256([]byte(creationSQL))
	return hex.EncodeToString(sum[:])
}

func CheckCreationSpace(ctx context.Context, q gateQuery) error {
	var valid bool
	err := q.QueryRow(ctx, `SELECT checksum=$1 AND
		(SELECT indisvalid AND indisunique AND indrelid='studio.projects'::regclass
		  AND pg_get_expr(indpred,indrelid)='creation_space' AND indnkeyatts=2
		  AND pg_get_indexdef(indexrelid,1,true)='organization_id'
		  AND pg_get_indexdef(indexrelid,2,true)='owner_id'
		  FROM pg_index WHERE indexrelid='studio.projects_one_creation_space'::regclass)
		AND (SELECT COUNT(*)=2 FROM pg_trigger WHERE tgname='project_creation_guard'
		  AND tgenabled='A' AND tgfoid='studio.guard_creation_space()'::regprocedure
		  AND NOT tgisinternal AND tgnargs=0 AND tgqual IS NULL AND tgattr=''::int2vector
		  AND ((tgrelid='studio.projects'::regclass AND tgtype=27)
		    OR (tgrelid='studio.project_members'::regclass AND tgtype=31)))
		FROM studio.project_extensions WHERE name='creation_space'`, creationDigest()).Scan(&valid)
	if err != nil {
		return err
	}
	if !valid {
		return errors.New("creation space migration or guards invalid")
	}
	return nil
}

func installCreationSpace(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, creationSQL); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "INSERT INTO studio.project_extensions VALUES('creation_space',$1)", creationDigest())
	return err
}

func UpgradeCreationSpace(ctx context.Context, db *pgxpool.Pool) error {
	if err := Check(ctx, db); err != nil {
		return err
	}
	if err := CheckCollaboration(ctx, db); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if err := advisoryCreationUpgrade(ctx, tx); err != nil {
			return err
		}
		var present bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM studio.project_extensions WHERE name='creation_space')").Scan(&present); err != nil {
			return err
		}
		if !present {
			if err := installCreationSpace(ctx, tx); err != nil {
				return err
			}
		}
		return CheckCreationSpace(ctx, tx)
	})
}

func advisoryCreationUpgrade(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(2026112601)"); err != nil {
		return err
	}
	var owner bool
	if err := tx.QueryRow(ctx, "SELECT session_user=migration_owner FROM studio.project_handoff WHERE singleton FOR SHARE").Scan(&owner); err != nil {
		return err
	}
	if !owner {
		return errors.New("creation space upgrade requires migration owner")
	}
	return nil
}
