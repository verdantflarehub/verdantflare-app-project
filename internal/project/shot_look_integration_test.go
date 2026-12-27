//go:build integration

package project

import (
	"errors"
	"testing"
)

func TestShotLookRecoveryAndPermissions(t *testing.T) {
	ctx := t.Context()
	f, _, _, restart := setupPublicationSource(t, lookFixture(t))
	human := f.principal
	human.ReviewOrigin = "human_interactive"
	req := shotLookRequest{ProjectID: f.source.ProjectID, ExpectedRevisionID: f.source.RevisionID, CommitID: newID()}
	req.Changes.Look = &shotLook{Material: "hero", State: "dark", Shots: []lookShot{{"E2", "S1", "SH003"}}}
	actor := human
	actor.SubjectID = newID()
	if _, err := restart().dashboardShotLook(ctx, actor, req); !errors.Is(err, ErrForbidden) {
		t.Fatal("unrelated actor", err)
	}
	result, err := restart().dashboardShotLook(ctx, human, req)
	if err != nil {
		t.Fatal(err)
	}
	again, err := restart().dashboardShotLook(ctx, human, req)
	if err != nil || again.RevisionID != result.RevisionID {
		t.Fatal("lost response recovery", err)
	}
	receipt, err := restart().Status(ctx, human, req.ProjectID, req.CommitID)
	h, _ := digest(req)
	if err != nil || receipt.RequestHash != h || receipt.State != "committed" {
		t.Fatal("receipt mismatch", err)
	}
	doc, err := restart().publicationDocument(ctx, human, req.ProjectID, result.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	rows := listOf(objectOf(doc.Root["ai_short_drama"])["usages"])
	if len(rows) != 3 || objectOf(rows[2])["human"] != true || objectOf(rows[2])["state_key"] != "dark" {
		t.Fatal("missing pin")
	}
	req.CommitID = newID()
	if _, err = restart().dashboardShotLook(ctx, human, req); !errors.Is(err, ErrConflict) {
		t.Fatal("stale edit", err)
	}
	req.ExpectedRevisionID = result.RevisionID
	req.CommitID = newID()
	req.Changes.Look.State = "day"
	if _, err = restart().dashboardShotLook(ctx, human, req); err != nil {
		t.Fatal("manual correction", err)
	}
}
