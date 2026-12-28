//go:build integration

package project

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync"
	"testing"

	"github.com/verdantflarehub/verdantflare-app-project/internal/coordination"
	"github.com/verdantflarehub/verdantflare-app-project/internal/testdb"
	"github.com/verdantflarehub/verdantflare-app-project/migrations"
)

func TestCreationSpaceIsolationAndRecovery(t *testing.T) {
	t.Setenv("PROJECT_CONTENT_CACHE_DIR", t.TempDir())
	ctx := t.Context()
	db := testdb.New(t)
	if err := migrations.ApplyFresh(ctx, db, 1, 1); err != nil {
		t.Fatal(err)
	}
	if err := migrations.ActivateFresh(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := migrations.UpgradeCreationSpace(ctx, db); err != nil {
		t.Fatal("migration replay", err)
	}
	store, err := coordination.NewStore(db, "project", 1, AuthorizeReservation)
	if err != nil {
		t.Fatal(err)
	}
	content := &entryArtifact{integrationArtifact: &integrationArtifact{versions: map[ContentRef]ContentVersion{}, bytes: map[ContentRef][]byte{}}}
	svc, err := NewService(ctx, db, content, integrationAssets{}, &coordination.Engine{Store: store, Peers: map[string]coordination.Peer{"world": &integrationPeer{}}})
	if err != nil {
		t.Fatal(err)
	}
	wire := newEntryWire(t, svc)
	p := Principal{OrganizationID: newID(), SubjectID: newID(), RequestID: newID()}
	lookup := creationSpaceRequest{Action: "lookup"}
	ensure := creationSpaceRequest{Action: "ensure"}
	if _, err := svc.creationSpace(ctx, p, ensure); !errors.Is(err, ErrNotReady) {
		t.Fatal("disabled write", err)
	}
	svc.EnableCreationSpace(true)

	if content.writeCount() != 0 {
		t.Fatal("unexpected initialization of creation space")
	}
	if got, err := svc.creationSpace(ctx, p, lookup); err != nil || got.State != "absent" || got.ProjectID != "" {
		t.Fatal(got, err)
	}
	// Both verified callers have no administrative header.
	var wg sync.WaitGroup
	var results [2]creationSpaceResult
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			caller := p
			caller.RequestID = newID()
			code, err := wire.call(caller, "project.creation_space", ensure, true, &results[i])
			if err != nil || code != 200 {
				t.Errorf("ensure: %d %v", code, err)
			}
		}()
	}
	wg.Wait()
	id := results[0].ProjectID
	if !ValidID(id) || results[0] != results[1] || results[0].State != "ready" {
		t.Fatal(results)
	}
	if writes := content.writeCount(); writes != 2 {
		t.Fatalf("expected only one initial document + manifest, got %d writes", writes)
	}
	other := Principal{OrganizationID: p.OrganizationID, SubjectID: newID(), RequestID: newID()}
	otherOrg := Principal{OrganizationID: newID(), SubjectID: p.SubjectID, RequestID: newID()}
	check := func(who Principal, tool string, input any, status int, out any) {
		t.Helper()
		who.RequestID = newID()
		got, err := wire.call(who, tool, input, false, out)
		if err != nil || got != status {
			t.Errorf("%s: got %d (%v), want %d", tool, got, err, status)
		}
	}
	t.Run("fixed audio registration", func(t *testing.T) {
		before, err := svc.Open(ctx, p, id, "")
		if err != nil {
			t.Fatal(err)
		}
		ref := ContentRef{StoreID: newID(), ArtifactID: newID(), VersionID: newID()}
		raw := personalAudioSample()
		hash := sha256.Sum256(raw)
		digest := hex.EncodeToString(hash[:])
		v := ContentVersion{SchemaVersion: 2, ContentRef: ref, Size: int64(len(raw)), MIME: "audio/wav", OrganizationID: p.OrganizationID, CreatedBy: newID(), SHA256: digest, Source: Source{ProjectID: id, Kind: "user_import"}}
		content.bytes[ref] = raw
		content.versions[ref] = v
		audio := map[string]any{"kind": "emotion", "expected_revision_id": before.RevisionID, "commit_id": newID(), "sha256": digest, "artifact_id": "vfa1_" + ref.VersionID}
		req := map[string]any{"action": "register_audio", "audio": audio}
		call := func(want int) {
			caller := p
			caller.RequestID = newID()
			var got creationSpaceResult
			status, err := wire.call(caller, "project.creation_space", req, true, &got)
			if status != want || status == 200 && (err != nil || got.ProjectID != id || got.State != "ready") {
				t.Fatalf("registration got %d %v, expected %d", status, err, want)
			}
		}

		call(403)
		v.CreatedBy = p.SubjectID
		content.versions[ref] = v
		writes := content.writeCount()
		commit := audio["commit_id"]
		delete(audio, "commit_id")

		call(400)
		audio["commit_id"] = commit

		if content.writeCount() != writes {
			t.Fatal("invalid request wrote content")
		}
		current, err := svc.Open(ctx, p, id, "")
		if err != nil || current.RevisionID != before.RevisionID {
			t.Fatal("invalid request changed revision", err)
		}
		audio["content_ref"] = ref

		call(400)
		delete(audio, "content_ref")
		call(200)
		call(200)
		after, err := svc.Open(ctx, p, id, "")
		if err != nil || after.RevisionID == before.RevisionID || after.ParentRevisionID != before.RevisionID {
			t.Fatal("unexpected revision after retry", err)
		}
		// A full owner read already populated the cache. A peer must still see
		// only the bootstrap revision, even when given the owner's exact IDs.
		var peer OpenResult
		check(other, "project.open", OpenRequest{ProjectID: id}, 200, &peer)
		if peer.CanWrite || peer.CanDelete || peer.ProjectID != id || peer.RevisionID != before.RevisionID ||
			peer.ManifestRef != before.ManifestRef || !contentEqual(peer.Manifest, before.Manifest) {
			t.Error("peer received more than the initial creation document")
		}
		for _, tool := range []string{"project.open", "project.budget_access"} {
			check(other, tool, OpenRequest{ProjectID: id}, 200, nil)
			check(other, tool, OpenRequest{ProjectID: id, RevisionID: before.RevisionID}, 200, nil)
			check(other, tool, OpenRequest{ProjectID: id, RevisionID: after.RevisionID}, 403, nil)
			check(other, tool, OpenRequest{ProjectID: id, RequireWrite: true}, 403, nil)
			check(otherOrg, tool, OpenRequest{ProjectID: id}, 403, nil)
			check(p, tool, OpenRequest{ProjectID: id, RevisionID: after.RevisionID, RequireWrite: true}, 200, nil)
		}
		permission := Permission{Action: "read", Version: &v, Access: &Access{}}
		if err := svc.AuthorizeArtifact(ctx, other, permission); !errors.Is(err, ErrForbidden) {
			t.Error("peer read an imported reference", err)
		}
		permission.Access = &Access{ProjectID: id, RevisionID: after.RevisionID}
		check(p, "project.authorize_content", permission, 200, nil)
		check(other, "project.authorize_content", permission, 403, nil)
		permission.Version = &ContentVersion{OrganizationID: p.OrganizationID, ContentRef: after.ManifestRef}
		check(other, "project.authorize_content", permission, 403, nil)
		permission.Access.RevisionID = before.RevisionID
		check(other, "project.authorize_content", permission, 403, nil)
		permission.Version.ContentRef = before.ManifestRef
		check(other, "project.authorize_content", permission, 200, nil)
	})
	if got, err := svc.creationSpace(ctx, p, lookup); err != nil || got != results[0] {
		t.Fatal(got, err)
	}
	if list, err := svc.List(ctx, p, ListRequest{}); err != nil || len(list.Items) != 0 {
		t.Fatal("space appeared in list", err)
	}
	for _, who := range []Principal{other, otherOrg} {
		if got, err := svc.creationSpace(ctx, who, lookup); err != nil || got.State != "absent" {
			t.Fatal("foreign lookup", got, err)
		}
		opened, err := svc.Open(ctx, who, id, "")
		if who.OrganizationID == p.OrganizationID {
			if err != nil || opened.ProjectID != id || opened.CanWrite || opened.CanDelete {
				t.Fatal("expected read-only organization work", err)
			}
			if err := writable(ctx, db, who, id); !errors.Is(err, ErrForbidden) {
				t.Fatal("organization reader obtained write access", err)
			}
		} else if !errors.Is(err, ErrForbidden) {
			t.Fatal("another organization read this work", err)
		}
	}
	if _, err := svc.ChangeMember(ctx, p, MemberChangeRequest{ProjectID: id, SubjectID: other.SubjectID, ChangeID: newID(), Role: "reader"}); !errors.Is(err, ErrForbidden) {
		t.Fatal("direct grant", err)
	}
	// A previous service binary must not be able to bypass the API restrictions.
	for _, statement := range []string{
		"UPDATE studio.projects SET creation_space=false WHERE project_id=$1",
		"UPDATE studio.projects SET deleted=true WHERE project_id=$1",
		"DELETE FROM studio.project_members WHERE project_id=$1",
	} {
		if _, err := db.Exec(ctx, statement, id); err == nil {
			t.Fatal("missing database guard", statement)
		}
	}
	if _, err := db.Exec(ctx, "INSERT INTO studio.project_members(organization_id,project_id,subject_id,role) VALUES ($1,$2,$3,'reader')", p.OrganizationID, id, other.SubjectID); err == nil {
		t.Fatal("database allowed another member")
	}
	group := newID()
	if _, err := svc.Collaboration(ctx, p, true, GroupRequest{Action: "create", GroupID: group, Name: "Test"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Collaboration(ctx, p, true, GroupRequest{Action: "share", GroupID: group, Revision: 1, ProjectID: id, Role: "editor"}); !errors.Is(err, ErrForbidden) {
		t.Fatal("group share", err)
	}
	admin := withLifecycleAdmin(ctx, p)
	opened, err := svc.Open(admin, p, id, "")
	if err != nil || opened.CanDelete || !opened.CanWrite {
		t.Fatal("owner access", err)
	}
	if _, err := svc.ChangeLifecycle(admin, p, LifecycleRequest{ProjectID: id, ChangeID: newID(), ExpectedRevisionID: opened.RevisionID, ExpectedLifecycleVersion: &opened.LifecycleVersion}, true); !errors.Is(err, ErrForbidden) {
		t.Fatal("delete", err)
	}
	// Same display name and category are not a system marker.
	ordinary, err := svc.Create(ctx, p, CreateRequest{CommitID: newID(), Name: "我的创作", Category: "media_creation", EntryPath: "creation.md", EntryText: "test"})
	if err != nil || ordinary.ProjectID == id {
		t.Fatal("ordinary creation", err)
	}
	if list, err := svc.List(ctx, p, ListRequest{}); err != nil || len(list.Items) != 1 || list.Items[0].ProjectID != ordinary.ProjectID {
		t.Fatal("ordinary visibility", err)
	}
	for _, tool := range []string{"project.open", "project.budget_access"} {
		check(other, tool, OpenRequest{ProjectID: ordinary.ProjectID}, 403, nil)
	}
	t.Run("organization media only", func(t *testing.T) {
		for _, tc := range []struct {
			service, mime string
			allowed       bool
		}{
			{"image", "image/png", true}, {"video", "video/mp4", true},
			{"music", "audio/mpeg", true}, {"speech", "audio/wav", true},
			{"speech", "application/json", false}, {"unknown", "audio/wav", false},
			{"image", "audio/wav", false},
		} {
			v := ContentVersion{ContentRef: ContentRef{StoreID: newID(), ArtifactID: newID(), VersionID: newID()},
				OrganizationID: p.OrganizationID, CreatedBy: p.SubjectID, MIME: tc.mime,
				Source: Source{Kind: "task_output", ProjectID: id, ServiceID: tc.service, RunID: newID()}}
			req := Permission{Action: "read", Access: &Access{}, Version: &v}
			if err := svc.AuthorizeArtifact(ctx, other, req); tc.allowed && err != nil || !tc.allowed && !errors.Is(err, ErrForbidden) {
				t.Errorf("peer read %s %s: %v", tc.service, tc.mime, err)
			}
			if err := svc.AuthorizeArtifact(ctx, otherOrg, req); !errors.Is(err, ErrForbidden) {
				t.Error("cross-organization read", err)
			}
			req.Action = "delete"
			if err := svc.AuthorizeArtifact(ctx, other, req); !errors.Is(err, ErrForbidden) {
				t.Error("peer delete", err)
			}
			req.Action, v.Source.ProjectID = "read", ordinary.ProjectID
			if err := svc.AuthorizeArtifact(ctx, other, req); !errors.Is(err, ErrForbidden) {
				t.Error("peer read a private ordinary project", err)
			}
		}
	})
	// Interrupted initialization resumes its first commit even after the rollout switch is disabled.
	content.fail = true
	if _, err := svc.creationSpace(ctx, other, ensure); !errors.Is(err, ErrDependency) {
		t.Fatal(err)
	}
	partial, err := findCreationSpace(ctx, db, other)
	if err != nil || partial.ready || partial.project == "" {
		t.Fatal("missing preparation", err)
	}
	if got, err := svc.creationSpace(ctx, other, lookup); err != nil || got.State != "preparing" || got.ProjectID != "" {
		t.Fatal("pending lookup", got, err)
	}
	content.fail = false
	svc.EnableCreationSpace(false)
	got, err := svc.creationSpace(ctx, other, ensure)
	if err != nil || got.ProjectID != partial.project || got.ProjectID == id {
		t.Fatal("resume", got, err)
	}
	check(other, "project.open", OpenRequest{ProjectID: got.ProjectID, RequireWrite: true}, 200, nil)
	check(other, "project.open", OpenRequest{ProjectID: id, RequireWrite: true}, 403, nil)
	if current, err := svc.Open(ctx, p, id, ""); err != nil || current.RevisionID != opened.RevisionID || current.ManifestRef != opened.ManifestRef {
		t.Fatal("a second writer changed the original project", err)
	}
}
