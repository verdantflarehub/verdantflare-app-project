package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// This is an internal service receipt. It is intentionally absent from MCP discovery.
type filmEvent struct {
	Project   string      `json:"project_id"`
	Attempt   string      `json:"attempt"`
	Operation string      `json:"operation_id"`
	Task      string      `json:"task_id"`
	Phase     string      `json:"phase"`
	Media     *ContentRef `json:"media,omitempty"`
	Hash      string      `json:"sha256,omitempty"`
}

func (s *Service) filmReplay(ctx context.Context, p Principal, id, op string, v any) (*filmResult, error) {
	c, e := loadCommit(ctx, s.db, p.OrganizationID, id, op)
	if errors.Is(e, ErrNotFound) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	hash, e := digest(v)
	if e != nil || c.Hash != hash || c.Actor != p.SubjectID || c.Plan.Film == nil {
		return nil, ErrIdempotency
	}
	if c.State == "preparing" {
		if _, e = s.resume(ctx, p, id, op); e != nil {
			return nil, e
		}
		c, e = loadCommit(ctx, s.db, p.OrganizationID, id, op)
		if e != nil {
			return nil, e
		}
	}
	if c.State != "committed" {
		return nil, ErrConflict
	}
	return &filmResult{id, c.Revision, c.Plan.Film}, nil
}
func (s *Service) filmReport(ctx context.Context, p Principal, r filmEvent) (any, error) {
	if !ValidID(r.Project) || !ValidID(r.Operation) || !ValidID(r.Attempt) || !filmKey.MatchString(r.Task) || !strings.HasPrefix(r.Task, "vec-") {
		return nil, ErrInvalid
	}
	if e := writable(ctx, s.db, p, r.Project); e != nil {
		return nil, e
	}
	if replay, e := s.filmReplay(ctx, p, r.Project, r.Operation, r); replay != nil || e != nil {
		return replay, e
	}
	cur, e := s.currentFilm(ctx, p, r.Project)
	if e != nil {
		return nil, e
	}
	if cur.State == nil || cur.State.Attempt != r.Attempt {
		return nil, ErrConflict
	}
	c, e := loadCommit(ctx, s.db, p.OrganizationID, r.Project, r.Attempt)
	if e != nil || c.Actor != p.SubjectID || c.State != "committed" {
		return nil, ErrForbidden
	}
	st := *cur.State
	switch r.Phase {
	case "submitted":
		if st.Phase != "approved" || r.Media != nil {
			return nil, ErrConflict
		}
	case "archived", "failed":
		if st.Phase != "submitted" || st.Task != r.Task {
			return nil, ErrConflict
		}
		if r.Phase == "archived" {
			if r.Media == nil || !r.Media.Valid() || !filmSHA.MatchString(r.Hash) {
				return nil, ErrInvalid
			}
			v, err := s.content.Metadata(ctx, p, *r.Media, Access{})
			if err != nil {
				return nil, err
			}
			if v.ContentRef != *r.Media || v.OrganizationID != p.OrganizationID || v.CreatedBy != p.SubjectID || v.Source.Kind != "task_output" || v.Source.ServiceID != "video" || v.Source.ProjectID != r.Project || v.Source.RunID != r.Task || v.MIME != "video/mp4" || v.SHA256 != r.Hash || v.Size < 1 {
				return nil, ErrForbidden
			}
		} else if r.Media != nil {
			return nil, ErrInvalid
		}
	default:
		return nil, ErrInvalid
	}
	st.Phase = r.Phase
	st.Task = r.Task
	st.Media = r.Media
	return s.saveFilm(ctx, p, r.Project, cur.Revision, r.Operation, r, st)
}

func newFilmDocument(st filmState, m Manifest) contentObject {
	return contentObject{"schema_version": 1, "kind": "project-content", "category": "creative_video", "creative_video": contentObject{
		"direction": "brand_film", "brief": contentObject{"key": "main", "file_id": m.EntryDocumentID, "goal": st.Shot.Intent},
		"rights": []any{}, "concepts": []any{}, "selected_concept_key": nil,
		"sequences": []any{contentObject{"key": "main", "shot_keys": []any{st.Shot.ShotID}}},
		"shots":     []any{contentObject{"key": st.Shot.ShotID, "planned_frames": st.Shot.seconds() * 24, "script_file_id": m.EntryDocumentID, "take_keys": []any{}}},
		"takes":     []any{}, "edits": []any{}, "delivery_variants": []any{}, "reviews": []any{}, "packages": []any{},
	}}
}
func filmJSON(v any) string { b, _ := json.MarshalIndent(v, "", "  "); return string(b) + "\n" }
func filmPlan(old Manifest, req CommitRequest, st filmState, document contentObject, docID string) (preparePlan, error) {
	root := "Production/" + st.Shot.ShotID + "/" + st.Draft + "/"
	var files []FileUpdate
	text := func(name, role string, v any, mime string) {
		data := filmJSON(v)
		files = append(files, FileUpdate{Path: root + name, Role: role, Text: &data, MIME: mime})
	}
	visible := st
	if strings.HasPrefix(st.Shot.Frame.Artifact, "vfa1_") {
		visible.Shot.Frame.Ref = ContentRef{}
	}
	switch st.Phase {
	case "planned":
		files = st.Sequence.files()
	case "cut":
		return planFilmCut(old, req, st, document, docID)
	case "preview":
		text("Shot.yaml", "script", visible.Shot, "text/plain")
		text("preview.json", "review", visible, "application/json")
		files = append(files, FileUpdate{Path: root + "start.png", Role: "reference", Content: &st.Shot.Frame.Ref})
	case "approved":
		text("approval.json", "review", visible, "application/json")
	case "submitted", "failed":
		text(st.Phase+".json", "review", visible, "application/json")
	case "archived":
		files = append(files, FileUpdate{Path: root + "take.mp4", Role: "video", Content: st.Media})
		text("receipt.json", "review", visible, "application/json")
	default:
		return preparePlan{}, ErrInvalid
	}
	req.Changes = &Changes{UpsertFiles: &files}
	plan, e := changed(old, req)
	if e != nil {
		return preparePlan{}, e
	}
	if document == nil {
		if (st.Phase != "preview" && st.Phase != "planned") || len(old.DomainDocuments) != 0 {
			return preparePlan{}, ErrConflict
		}
		document = newFilmDocument(st, old)
		docID = newID()
		plan.Manifest.Files = append(plan.Manifest.Files, File{ID: docID, Path: "Production/project-content.json", Role: "document"})
		plan.Manifest.DomainDocuments = []DomainDocument{{Type: "project-content", FileID: docID}}
	}
	creative := objectOf(document["creative_video"])
	if st.Phase == "planned" {
		st.Sequence.populate(creative, plan.Manifest.Files)
	}
	shots, err := indexObjects(creative["shots"], "shots")
	if err != nil || (st.Sequence == nil && len(shots) != 1) || (st.Sequence != nil && len(shots) != len(st.Sequence.Shots)) {
		return preparePlan{}, ErrConflict
	}
	shot := shots[st.Shot.ShotID]
	if shot == nil && st.Phase != "planned" {
		return preparePlan{}, ErrConflict
	}
	if st.Phase == "preview" && st.Sequence == nil {
		shot["planned_frames"] = st.Shot.seconds() * 24
	}
	for _, f := range plan.Manifest.Files {
		if f.Path == root+"take.mp4" {
			st.File = f.ID
		}
		if f.Path == root+"start.png" && st.Phase == "preview" {
			shot["storyboard_file_id"] = f.ID
			if st.Sequence != nil && st.Parent == "" {
				creative["rights"] = append(listOf(creative["rights"]), contentObject{"key": st.Draft, "subject_kind": "file", "subject_key": f.ID, "status": "unverified", "evidence_file_id": nil})
			}
		}
	}
	if st.Phase == "archived" {
		if !ValidID(st.File) {
			return preparePlan{}, ErrInvalid
		}
		run := RunRef{ServiceID: "video", RunID: st.Task}
		plan.Manifest.RunRefs = append(plan.Manifest.RunRefs, run)
		take := contentObject{"key": st.Draft, "shot_key": st.Shot.ShotID, "file_id": st.File, "status": "candidate", "run_ref": contentObject{"service_id": run.ServiceID, "run_id": run.RunID}, "input_file_ids": []any{shot["storyboard_file_id"]}}
		shot["take_keys"] = append(listOf(shot["take_keys"]), st.Draft)
		creative["takes"] = append(listOf(creative["takes"]), take)
		if st.Sequence != nil {
			if st.Media == nil || !st.Media.Valid() {
				return preparePlan{}, ErrInvalid
			}
			st.Takes = append(st.Takes, filmTake{Shot: st.Shot.ShotID, Key: st.Draft, File: st.File, Task: st.Task, Ref: *st.Media})
		}
	}
	if st.Phase == "planned" || st.Phase == "preview" || st.Phase == "archived" {
		data := filmJSON(document)
		if _, e = creativeShape([]byte(data), plan.Manifest); e != nil {
			return preparePlan{}, fmt.Errorf("film document: %w", e)
		}
		plan.Writes = append(plan.Writes, TextWrite{WriteID: newID(), FileID: docID, Text: data, MIME: "application/json"})
	}
	plan.Film = &st
	return plan, nil
}
func (s *Service) saveFilm(ctx context.Context, p Principal, id, expected, op string, original any, st filmState) (any, error) {
	req := CommitRequest{ProjectID: id, ExpectedRevisionID: expected, CommitID: op, Changes: &Changes{}}
	prev, _, err := revision(ctx, s.db, p.OrganizationID, id, expected)
	if err != nil {
		return nil, err
	}
	var doc contentObject
	var docID string
	for _, d := range prev.DomainDocuments {
		if d.Type != "project-content" {
			continue
		}
		for _, file := range prev.Files {
			if file.ID != d.FileID {
				continue
			}
			data, e := s.content.Read(ctx, p, file.Content, Access{ProjectID: id, RevisionID: expected}, MaxManifestBytes)
			if e != nil {
				return nil, e
			}
			if json.Unmarshal(data, &doc) != nil || doc == nil {
				return nil, ErrInvalid
			}
			docID = file.ID
		}
	}
	out, e := s.commitPreparedTx(ctx, p, req, original, false, func(tx pgx.Tx, m Manifest, r CommitRequest) (preparePlan, error) {
		if st.Cut != nil && len(st.Cut.DramaClips) > 0 {
			if err := st.Cut.bindRanges(ctx, tx, p.OrganizationID, m, doc, st.Takes); err != nil {
				return preparePlan{}, err
			}
			if err := s.bindSingleTakes(ctx, tx, p, m, r.ExpectedRevisionID, doc, st.Cut, st.Takes); err != nil {
				return preparePlan{}, err
			}
		}
		plan, err := filmPlan(m, r, st, doc, docID)
		if err == nil && st.Phase == "preview" {
			// Only a verified draft reaches this point. Store the prior
			// commitment separately from the public shot and preview.
			draft, ok := original.(filmApply)
			if !ok || draft.Action != "draft" || receiptHash(draft.Receipt) == "" {
				return preparePlan{}, ErrNotReady
			}
			plan.FilmRehearsal = receiptHash(draft.Receipt)
		}
		return plan, err
	})
	if e != nil {
		return nil, e
	}
	return s.filmReplay(ctx, p, out.ProjectID, op, original)
}

// Reserved for the authenticated media service. Never accept an actor in the payload.
type filmResolve struct {
	Project string `json:"project_id"`
	Attempt string `json:"attempt"`
}

func (s *Service) resolveFilm(ctx context.Context, p Principal, r filmResolve) (any, error) {
	if !ValidID(r.Project) || !ValidID(r.Attempt) {
		return nil, ErrInvalid
	}
	if err := writable(ctx, s.db, p, r.Project); err != nil {
		return nil, err
	}
	result, err := s.currentFilm(ctx, p, r.Project)
	if err != nil {
		return nil, err
	}
	if result.State == nil || result.State.Attempt != r.Attempt {
		return nil, ErrConflict
	}
	c, err := loadCommit(ctx, s.db, p.OrganizationID, r.Project, r.Attempt)
	if err != nil || c.Actor != p.SubjectID || c.State != "committed" || c.Plan.Film == nil || c.Plan.Film.Digest != result.State.Digest {
		return nil, ErrForbidden
	}
	if result.State.Phase == "approved" {
		if result.State.Version != filmIndex.Version || c.Revision != result.Revision || c.Plan.Film.Phase != "approved" || c.Plan.Film.Attempt != r.Attempt {
			return nil, ErrConflict
		}
		if err := s.verifyFilmDraft(ctx, p, r.Project, c.Expected, *result.State); err != nil {
			return nil, err
		}
	}
	return result, nil
}
