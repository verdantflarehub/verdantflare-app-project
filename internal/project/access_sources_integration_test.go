//go:build integration

package project

import (
	"context"
	"errors"
	"testing"

	"github.com/verdantflarehub/verdantflare-app-project/internal/coordination"
	"github.com/verdantflarehub/verdantflare-app-project/internal/testdb"
	"github.com/verdantflarehub/verdantflare-app-project/migrations"
)

func TestProjectAccessSourcesAfterDeparture(t *testing.T) {
	t.Setenv("PROJECT_CONTENT_CACHE_DIR", t.TempDir())
	ctx := context.Background()
	db := testdb.New(t)
	if err := migrations.ApplyFresh(ctx, db, 1, 1); err != nil {
		t.Fatal(err)
	}
	if err := migrations.ActivateFresh(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := migrations.CheckCollaboration(ctx, db); err != nil {
		t.Fatal(err)
	}
	store, err := coordination.NewStore(db, "project", 1, AuthorizeReservation)
	if err != nil {
		t.Fatal(err)
	}
	engine := &coordination.Engine{Store: store, Peers: map[string]coordination.Peer{"world": &integrationPeer{}}}
	svc, err := NewService(ctx, db, &integrationArtifact{versions: map[ContentRef]ContentVersion{}, bytes: map[ContentRef][]byte{}}, integrationAssets{}, engine)
	if err != nil {
		t.Fatal(err)
	}
	owner := Principal{OrganizationID: newID(), SubjectID: newID(), RequestID: newID()}
	user := Principal{OrganizationID: owner.OrganizationID, SubjectID: newID(), RequestID: newID()}
	team, other := newID(), newID()
	change := func(r GroupRequest) {
		t.Helper()
		owner.RequestID = newID()
		if _, err := svc.Collaboration(ctx, owner, true, r); err != nil {
			t.Fatal(r.Action, err)
		}
	}
	change(GroupRequest{Action: "create", GroupID: team, Name: "Production"})
	change(GroupRequest{Action: "create", GroupID: other, Name: "Editing"})
	change(GroupRequest{Action: "member", GroupID: team, Member: user.SubjectID, Revision: 1, Role: "creator"})
	change(GroupRequest{Action: "member", GroupID: other, Member: user.SubjectID, Revision: 1, Role: "reader"})
	include := true
	list, err := svc.List(ctx, user, ListRequest{IncludeCreationGroups: &include})
	if err != nil || len(list.Items) != 0 || list.CreationGroups == nil || len(*list.CreationGroups) != 1 || (*list.CreationGroups)[0].ID != team {
		t.Fatal("wrong eligible destinations", err)
	}
	request := CreateRequest{CommitID: newID(), Name: "Access test", Category: "ai_short_drama", EntryPath: "brief.md", EntryText: "# Test", GroupID: other}
	if _, err = svc.Create(ctx, user, request); !errors.Is(err, ErrForbidden) {
		t.Fatal("reader created project", err)
	}
	request.CommitID = newID()
	request.GroupID = team
	created, err := svc.Create(ctx, owner, request)
	if err != nil {
		t.Fatal(err)
	}
	project := created.ProjectID
	wire := newEntryWire(t, svc)
	tryName := "Permission probe"
	changeRequest := CommitRequest{ProjectID: project, ExpectedRevisionID: created.RevisionID, CommitID: newID(), Changes: &Changes{Metadata: &MetadataChange{Name: &tryName}}}

	check := func(want string, count int) {
		t.Helper()
		opened, err := svc.Open(ctx, user, project, "")
		for _, mcp := range []bool{false, true} {
			for _, writable := range []bool{false, true} {
				user.RequestID = newID()
				var list ListResult
				status, e := wire.call(user, "project.list", ListRequest{Category: "ai_short_drama", RequireWrite: writable}, mcp, &list)
				visible := want == "editor" || want == "reader" && !writable
				if e != nil || status != 200 || list.NextCursor != "" || visible && len(list.Items) != 1 || !visible && len(list.Items) != 0 {
					t.Fatalf("catalog mcp=%t role=%s writable=%t status=%d count=%d err=%v", mcp, want, writable, status, len(list.Items), e)
				}
				if visible {
					item := list.Items[0]
					if item.ProjectID != project || item.HeadRevisionID != created.RevisionID || item.CanDelete || item.IsOwner || item.CanWrite != (want == "editor") {
						t.Fatalf("wrong catalog grant mcp=%t role=%s", mcp, want)
					}
				}
			}
			user.RequestID = newID()
			var result OpenResult
			var out any = &result
			if want == "none" {
				out = nil
			}
			status, e := wire.call(user, "project.open", OpenRequest{ProjectID: project, RevisionID: created.RevisionID}, mcp, out)
			if want == "none" {
				if e != nil || status != 403 {
					t.Fatalf("revoked open mcp=%t status=%d err=%v", mcp, status, e)
				}
			} else if e != nil || status != 200 || len(result.AccessSources) != count || result.CanWrite != (want == "editor") || result.CanDelete {
				t.Fatalf("open mcp=%t expected=%s count=%d status=%d err=%v sources=%d", mcp, want, count, status, e, len(result.AccessSources))
			}
			if want != "editor" {
				user.RequestID = newID()
				status, e = wire.call(user, "project.commit", changeRequest, mcp, nil)
				if e != nil || status != 403 {
					t.Fatalf("revoked write mcp=%t status=%d err=%v", mcp, status, e)
				}
			}
			t.Logf("permission mcp=%t role=%s sources=%d", mcp, want, count)
		}

		if want == "none" {
			if !errors.Is(err, ErrForbidden) {
				t.Fatal("access not revoked", err)
			}
			return
		}
		if err != nil || len(opened.AccessSources) != count || opened.CanWrite != (want == "editor") || opened.CanDelete {
			t.Fatal("wrong project rights", want, err)
		}
	}
	check("editor", 1)
	change(GroupRequest{Action: "share", GroupID: other, Revision: 2, ProjectID: project, Role: "editor"})
	direct := GroupRequest{Action: "direct", ProjectID: project, Member: user.SubjectID, Role: "editor", ChangeID: newID()}
	change(direct)
	change(direct)
	check("editor", 3)
	change(GroupRequest{Action: "member", GroupID: team, Revision: 3, Member: user.SubjectID, Role: "none"})
	check("editor", 2)
	view, err := svc.Collaboration(ctx, user, false, GroupRequest{Action: "list"})
	if err != nil {
		t.Fatal(err)
	}
	visible := view.(map[string]any)
	if len(visible["groups"].([]Group)) != 1 || len(visible["direct"].([]invitation)) != 1 {
		t.Fatal("unexpected source count")
	}
	change(GroupRequest{Action: "member", GroupID: team, Revision: 4, Member: user.SubjectID, Role: "reader"})
	leave := GroupRequest{Action: "member", GroupID: team, Revision: 5, Member: user.SubjectID, Role: "none", Revoke: map[string]string{project: "reader"}}
	if _, err = svc.Collaboration(ctx, owner, true, leave); !errors.Is(err, ErrConflict) {
		t.Fatal("stale invitation not rejected", err)
	}
	check("editor", 3)
	leave.Revoke[project] = "editor"
	change(leave)
	check("reader", 1)
	change(GroupRequest{Action: "member", GroupID: other, Revision: 3, Member: user.SubjectID, Role: "none"})
	check("none", 0)
	opened, err := svc.Open(ctx, owner, project, "")
	if err != nil || !opened.CanDelete {
		t.Fatal("lost owner", err)
	}

	zero := int64(0)
	op := LifecycleRequest{ProjectID: project, ExpectedRevisionID: opened.HeadRevisionID, ExpectedLifecycleVersion: &zero, ChangeID: newID()}
	if _, err = svc.ChangeLifecycle(withLifecycleAdmin(ctx, user), user, op, true); !errors.Is(err, ErrForbidden) {
		t.Fatal("former member gained deletion", err)
	}
	// Project creation reserves the grant until the worker delivers its receipt.
	if _, err = svc.ChangeLifecycle(ctx, owner, op, true); !errors.Is(err, ErrBusy) {
		t.Fatal("owner delete before delivery", err)
	}
	if err = engine.Deliver(ctx); err != nil {
		t.Fatal("creation receipt delivery", err)
	}
	removed, err := svc.ChangeLifecycle(ctx, owner, op, true)
	if err != nil || !removed.Deleted {
		t.Fatal("owner delete", err)
	}
	query := LifecycleStatusRequest{ProjectID: project, ChangeID: op.ChangeID}
	if got, e := svc.LifecycleStatus(ctx, owner, query); e != nil || got != removed {
		t.Fatal("owner lost receipt", e)
	}
	if _, e := svc.LifecycleStatus(withLifecycleAdmin(ctx, user), user, query); !errors.Is(e, ErrForbidden) {
		t.Fatal("foreign receipt", e)
	}
	deleted := true
	items, e := svc.List(ctx, owner, ListRequest{Deleted: &deleted})
	if e != nil || len(items.Items) != 1 || !items.Items[0].CanDelete || !items.Items[0].IsOwner {
		t.Fatal("lost recoverable project", e)
	}
	op.ChangeID = newID()
	op.ExpectedLifecycleVersion = &removed.LifecycleVersion
	if back, e := svc.ChangeLifecycle(ctx, owner, op, false); e != nil || back.Deleted {
		t.Fatal("owner restore", e)
	}
}
