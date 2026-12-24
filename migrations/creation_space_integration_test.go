//go:build integration

package migrations

import (
	"testing"

	"github.com/google/uuid"
	"github.com/verdantflarehub/verdantflare-app-project/internal/testdb"
)

func TestCreationSpaceUpgradePreservesExistingProjects(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	if err := ApplyFresh(ctx, db, 1, 1); err != nil {
		t.Fatal(err)
	}
	if err := ActivateFresh(ctx, db); err != nil {
		t.Fatal(err)
	}
	// Reconstruct the pre-0008 schema only in the disposable test database.
	if _, err := db.Exec(ctx, `
		DROP TRIGGER project_creation_guard ON studio.project_members;
		DROP TRIGGER project_creation_guard ON studio.projects;
		DROP FUNCTION studio.guard_creation_space();
		ALTER TABLE studio.projects DROP COLUMN creation_space;
		DELETE FROM studio.project_extensions WHERE name='creation_space'`); err != nil {
		t.Fatal(err)
	}
	org, owner, reader := uuid.New(), uuid.New(), uuid.New()
	for range 2 {
		id := uuid.New()
		if _, err := db.Exec(ctx, `INSERT INTO studio.projects(project_id, organization_id, owner_id, name, category)
			VALUES($1,$2,$3,'我的创作','media_creation')`, id, org, owner); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO studio.project_members(organization_id,project_id,subject_id,role)
			VALUES ($1,$2,$3,'owner'), ($1,$2,$4,'reader')`, org, id, owner, reader); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := UpgradeCreationSpace(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM studio.projects p JOIN studio.project_members m
		USING(organization_id, project_id) WHERE NOT p.creation_space AND p.owner_id=$1
		AND p.name='我的创作' AND p.category='media_creation' AND m.subject_id=$2 AND m.role='reader'`,
		owner, reader).Scan(&count); err != nil || count != 2 {
		t.Fatalf("preexisting projects or access changed: count=%d err=%v", count, err)
	}
}
