//go:build integration

package project

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/verdantflarehub/verdantflare-app-project/internal/coordination"
	"github.com/verdantflarehub/verdantflare-app-project/internal/testdb"
	"github.com/verdantflarehub/verdantflare-app-project/migrations"
)

func (a *entryArtifact) QuotePersonalAudio(_ context.Context, p Principal, pid, mediaID, sha string) error {
	for ref, v := range a.versions {
		if mediaID == "vfa1_"+ref.VersionID && v.CreatedBy == p.SubjectID && v.OrganizationID == p.OrganizationID && v.Source.ProjectID == pid && v.SHA256 == sha {
			return nil
		}
	}
	return ErrForbidden
}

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
	quote := func(t *testing.T, actor Principal, req any, want int) {
		t.Helper()
		actor.RequestID = newID()
		var q struct {
			Tool, Status string
			Basis        struct{ Action string }
			Items        []any
		}
		code, err := wire.call(actor, "project.budget", map[string]any{"tool": "project.creation_space", "arguments": req}, true, &q)
		if err != nil || code != want || want == 200 && (q.Tool != "project.creation_space" || q.Status != "free" || q.Basis.Action == "" || len(q.Items) != 0) {
			t.Fatalf("quote %d want %d: %v", code, want, err)
		}
	}
	quote(t, p, ensure, 409)
	quote(t, p, lookup, 200)
	svc.EnableCreationSpace(true)
	quote(t, p, ensure, 200)
	if content.writeCount() != 0 {
		t.Fatal("budget initialized creation space")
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
		quote(t, p, req, 403)
		call(403)
		v.CreatedBy = p.SubjectID
		content.versions[ref] = v
		writes := content.writeCount()
		commit := audio["commit_id"]
		delete(audio, "commit_id")
		quote(t, p, req, 200)
		quote(t, p, req, 200)
		call(400)
		audio["commit_id"] = commit
		quote(t, p, req, 200)
		audio["expected_revision_id"] = newID()
		quote(t, p, req, 409)
		audio["expected_revision_id"] = before.RevisionID
		audio["sha256"] = strings.Repeat("a", 64)
		quote(t, p, req, 403)
		audio["sha256"] = digest
		stranger := p
		stranger.SubjectID = newID()
		quote(t, stranger, req, 409)
		audio["kind"] = "voice"
		audio["label"] = "test"
		audio["engine"] = "indextts2"
		audio["model_manifest_sha256"] = strings.Repeat("1", 64)
		quote(t, p, req, 200)
		audio["kind"] = "emotion"
		for _, key := range []string{"label", "engine", "model_manifest_sha256"} {
			delete(audio, key)
		}
		if content.writeCount() != writes {
			t.Fatal("audio quote wrote content")
		}
		current, err := svc.Open(ctx, p, id, "")
		if err != nil || current.RevisionID != before.RevisionID {
			t.Fatal("quote changed revision", err)
		}
		audio["content_ref"] = ref
		quote(t, p, req, 400)
		call(400)
		delete(audio, "content_ref")
		call(200)
		call(200)
		after, err := svc.Open(ctx, p, id, "")
		if err != nil || after.RevisionID == before.RevisionID || after.ParentRevisionID != before.RevisionID {
			t.Fatal("unexpected revision after retry", err)
		}
	})
	if got, err := svc.creationSpace(ctx, p, lookup); err != nil || got != results[0] {
		t.Fatal(got, err)
	}
	if list, err := svc.List(ctx, p, ListRequest{}); err != nil || len(list.Items) != 0 {
		t.Fatal("space appeared in list", err)
	}
	other := Principal{OrganizationID: p.OrganizationID, SubjectID: newID(), RequestID: newID()}
	otherOrg := Principal{OrganizationID: newID(), SubjectID: p.SubjectID, RequestID: newID()}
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
}
