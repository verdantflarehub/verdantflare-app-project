//go:build integration

package project

import (
	"errors"
	"testing"
)

func TestDefaultLook(t *testing.T) {
	for _, kind := range []string{"character", "wardrobe"} {
		t.Run(kind, func(t *testing.T) {
			fixture := frameFixture(t)
			d := objectOf(fixture.root["ai_short_drama"])
			uniqueDramaObject(d["globals"], "hero")["kind"] = kind
			first, last, child := lookShot{"E2", "S1", "SH003"}, lookShot{"E2", "S1", "SH004"}, lookShot{"E1", "S1", "SH003"}
			// A hand-chosen state can have the very same name/key as the inherited state.
			if err := (shotLook{Material: "hero", State: "day", Shots: []lookShot{first}}).apply(d, newID()); err != nil {
				t.Fatal(err)
			}
			versions := []File{fixture.source.Manifest.Files[len(fixture.source.Manifest.Files)-1]}
			for _, name := range []string{"day", "other"} {
				file := File{ID: newID(), Role: "reference", Path: "looks/" + name + ".png", Content: ContentRef{newID(), newID(), newID()}}
				fixture.source.Manifest.Files = append(fixture.source.Manifest.Files, file)
				fixture.data[file.Content] = []byte(name)
				versions = append(versions, file)
			}
			f, _, _, start := setupPublicationSource(t, fixture)
			s := start()
			ctx, p := t.Context(), f.principal
			p.ReviewOrigin = "human_interactive"
			head := f.source.RevisionID
			const key = "look/hero/day"
			request := func(file File, base string) shotLookRequest {
				r := shotLookRequest{ProjectID: f.source.ProjectID, ExpectedRevisionID: head, CommitID: newID()}
				r.Changes.Look = &shotLook{Default: true, Material: "hero", State: "day", Version: base, Shots: []lookShot{}, Image: &frameChoice{key, file.ID, file.Content.VersionID}}
				return r
			}
			for _, mutate := range []func(*shotLook){
				func(e *shotLook) { e.Default = false },
				func(e *shotLook) { e.Shots = []lookShot{first} },
				func(e *shotLook) { e.State = "child" },
				func(e *shotLook) { e.Image.Object = "look/E2/S1/SH003/hero" },
				func(e *shotLook) { e.Image.Version = newID() },
				func(e *shotLook) { e.Reuse = "unknown" },
			} {
				r := request(versions[1], "")
				mutate(r.Changes.Look)
				if _, e := s.dashboardShotLook(ctx, p, r); e == nil {
					t.Fatal("invalid default edit")
				}
			}
			adopt := func(r shotLookRequest) string {
				t.Helper()
				res, err := s.dashboardShotLook(ctx, p, r)
				if err != nil {
					t.Fatal("adopt", err)
				}
				again, e := start().dashboardShotLook(ctx, p, r)
				if e != nil || again.RevisionID != res.RevisionID {
					t.Fatal("lost receipt", e)
				}
				if e = ValidateDramaContent(publicationJSON(t, fixture.root), fixture.source.Manifest); e != nil {
					t.Fatal(e)
				}
				body, e := s.readDramaRevision(ctx, p, res.Manifest, res.RevisionID)
				if e != nil || !contentEqual(d["usages"], body["usages"]) {
					t.Fatal("usages changed", e)
				}
				g := lookOwner(body, key)
				v := defaultLookVersion(g, "day")
				board, e := readWorkbench(res.Manifest)
				pin := board[key]["adopted"]
				if e != nil || !pin.Human || pin.Version != r.CommitID || pin.Value != r.Changes.Look.Image.File || pin.FileVersion != r.Changes.Look.Image.Version || v == "" || defaultLookVersion(g, "child") != "" {
					t.Fatal("wrong pin", e)
				}
				if e = checkDramaSelections(body, res.Manifest); e != nil {
					t.Fatal(e)
				}
				for _, shot := range []lookShot{first, last, child} {
					a := CrewAssignment{Revision: head, TargetKind: "shot", EpisodeKey: shot.Episode, SceneKey: shot.Scene, TargetKey: shot.Shot}
					var check crewInputCheck
					current, e := check.current(s, ctx, s.db, p, a, res.RevisionID, res.Manifest)
					if e != nil || current != (shot != last) {
						t.Fatal("wrong crew scope", shot, e)
					}
				}
				if e := protectFrameEdits(body, body, res.Manifest); e != nil {
					t.Fatal("unchanged selection", e)
				}
				if !errors.Is(protectFrameEdits(body, d, res.Manifest), ErrForbidden) {
					t.Fatal("agent cleared default")
				}
				head = res.RevisionID
				return v
			}
			firstVersion := adopt(request(versions[1], ""))
			if _, err := s.dashboardShotLook(ctx, p, request(versions[2], "")); !errors.Is(err, ErrConflict) {
				t.Fatal("missing original", err)
			}
			next := adopt(request(versions[2], firstVersion))
			r := request(versions[1], next)
			r.Changes.Look.Reuse = firstVersion
			if adopt(r) != firstVersion {
				t.Fatal("failed to reselect historical version")
			}
			// Pin the current default for this one shot. Changing the default again
			// must now leave the shot's assigned input unchanged.
			pin := request(versions[1], "")
			pin.Changes.Look = &shotLook{Material: "hero", State: "day", Version: firstVersion, Shots: []lookShot{last}}
			pinned, e := s.dashboardShotLook(ctx, p, pin)
			if e != nil {
				t.Fatal(e)
			}
			head = pinned.RevisionID
			r = request(versions[2], firstVersion)
			r.Changes.Look.Reuse = next
			changed, e := s.dashboardShotLook(ctx, p, r)
			if e != nil {
				t.Fatal(e)
			}
			var check crewInputCheck
			current, e := check.current(s, ctx, s.db, p, CrewAssignment{Revision: head, TargetKind: "shot", EpisodeKey: last.Episode, SceneKey: last.Scene, TargetKey: last.Shot}, changed.RevisionID, changed.Manifest)
			if e != nil || !current {
				t.Fatal("fixed version invalidated", e)
			}
		})
	}
}

func TestDefaultLookOriginalUsesImageBeforePreview(t *testing.T) {
	g := contentObject{
		"states":            []any{contentObject{"key": "day"}},
		"selected_versions": []any{contentObject{"state_key": "day", "purpose": "image", "version_key": "v"}},
		"versions": []any{contentObject{"key": "v", "state_key": "day", "file_refs": []any{
			contentObject{"file_id": "thumb", "purpose": "preview"}, contentObject{"file_id": "main", "purpose": "image"},
		}}},
	}
	m := Manifest{Files: []File{{ID: "thumb", Path: "preview.png"}, {ID: "main", Path: "selected.png"}}}
	if got, e := lookOriginal(g, m, "day", ""); e != nil || got != "main" {
		t.Fatal(got, e)
	}
}
