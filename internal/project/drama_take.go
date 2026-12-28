package project

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// A filename or an editable shot.run_ref is not an assignment. Use the worker's
// immutable registration and the director's dispatch for that same generation.
type takeDispatch struct {
	Task       string
	Generation string
	Event      string
	Registered time.Time
	Assignment CrewAssignment
}

// Registrations after creation cannot claim this output or displace its owner.
func originalTakeDispatch(ctx context.Context, tx pgx.Tx, org, project string, v ContentVersion) (takeDispatch, error) {
	rows, err := tx.Query(ctx, `SELECT r.task_id::text, r.generation::text, r.event_id::text, r.created_at, d.payload->'assignment'
 FROM studio.project_crew_events r
 JOIN studio.project_crew_events d USING (organization_id, project_id, task_id, generation)
 WHERE r.organization_id=$1 AND r.project_id=$2 AND r.action='submit' AND r.receipt ? 'run'
 AND r.payload#>>'{submission,service_id}'=$3 AND r.payload#>>'{submission,run_id}'=$4
 AND r.created_at < $5 AND d.action IN ('dispatch','reassign') LIMIT 2`, org, project, v.Source.ServiceID, v.Source.RunID, v.CreatedAt)
	if err != nil {
		return takeDispatch{}, err
	}
	d, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[takeDispatch])
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, pgx.ErrTooManyRows) {
		return takeDispatch{}, ErrConflict
	}
	return d, err
}

// Both the original version-based layout and the current run-based layout
// persist the delivery receipt as the first write of a take. Read that
// committed receipt even if a later revision renamed or removed its file.
// Only the immutable dispatch establishes ownership, never a project path.
func archivedTake(ctx context.Context, tx pgx.Tx, org, project string, d takeDispatch, run RunRef) (bool, error) {
	rows, err := tx.Query(ctx, `SELECT plan#>>'{writes,0,text}' FROM studio.project_commits
 WHERE organization_id=$1 AND project_id=$2 AND state='committed' AND created_at >= $3
 AND strpos(plan#>>'{writes,0,text}', $4) > 0`, org, project, d.Registered, d.Event)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return false, err
		}
		var receipt struct {
			Task  string `json:"task_id"`
			Event string `json:"run_event_id"`
			Run   RunRef `json:"run_ref"`
		}
		if json.Unmarshal([]byte(raw), &receipt) == nil && receipt.Task == d.Task && receipt.Event == d.Event && receipt.Run == run {
			return true, nil
		}
	}
	return false, rows.Err()
}

func (s *Service) prepareDramaTake(ctx context.Context, tx pgx.Tx, p Principal, m Manifest, r CommitRequest, v ContentVersion) (preparePlan, error) {
	if m.Category != "ai_short_drama" {
		return preparePlan{}, ErrForbidden
	}
	run := RunRef{ServiceID: "video", RunID: v.Source.RunID}
	recordPath := fmt.Sprintf("Candidates/video/%x.json", sha256.Sum256([]byte(run.RunID)))
	for _, f := range m.Files {
		if f.Content.VersionID == v.VersionID || f.Path == recordPath {
			return preparePlan{}, ErrConflict
		}
	}
	d, err := originalTakeDispatch(ctx, tx, p.OrganizationID, m.ProjectID, v)
	if err != nil {
		return preparePlan{}, err
	}
	a := d.Assignment
	if v.Source.ServiceID != "video" || a.Kind != "crew" || a.Stage != "shooting" || a.TargetKind != "shot" ||
		a.EpisodeKey == "" || a.SceneKey == "" || a.TargetKey == "" || len(a.Inputs) == 0 {
		return preparePlan{}, ErrConflict
	}
	doc, err := s.readPublicationDocument(ctx, p, OpenResult{Result: Result{Manifest: m, RevisionID: r.ExpectedRevisionID, ProjectID: m.ProjectID}})
	if err != nil {
		return preparePlan{}, err
	}
	inputs := crewInputCheck{after: doc.Root}
	current, err := inputs.current(s, ctx, tx, p, a, r.ExpectedRevisionID, m)
	if err != nil {
		return preparePlan{}, err
	}
	if !current || !crewRefs(a.Inputs, m) {
		return preparePlan{}, ErrConflict
	}

	root := doc.Root
	ep := uniqueDramaObject(objectOf(root["ai_short_drama"])["episodes"], a.EpisodeKey)
	scene := uniqueDramaObject(ep["scenes"], a.SceneKey)
	shot := uniqueDramaObject(scene["shots"], a.TargetKey)
	if shot == nil {
		return preparePlan{}, ErrConflict
	}
	// A pending run can already be visible beside older takes. Only its
	// own first delivery is allowed, irrespective of those other results.
	if a.Revision != r.ExpectedRevisionID {
		archived, err := archivedTake(ctx, tx, p.OrganizationID, m.ProjectID, d, run)
		if err != nil {
			return preparePlan{}, err
		}
		if archived {
			return preparePlan{}, ErrConflict
		}
	}
	runs := slices.Clone(m.RunRefs)
	linked := false
	for _, prior := range m.RunRefs {
		if prior.RunID != run.RunID {
			continue
		}
		if prior != run || linked {
			return preparePlan{}, ErrConflict
		}
		linked = true
	}
	if linked {
		path := "episodes/" + a.EpisodeKey + "/scenes/" + a.SceneKey + "/shots/" + a.TargetKey
		for name, owner := range dramaOwners(objectOf(root["ai_short_drama"])) {
			if name != path && objectOf(owner["run_ref"])["run_id"] == run.RunID {
				return preparePlan{}, ErrConflict
			}
		}
		if len(listOf(shot["result_file_ids"])) == 0 && shot["run_ref"] != nil && objectOf(shot["run_ref"])["run_id"] != run.RunID {
			return preparePlan{}, ErrConflict
		}
	} else {
		runs = append(runs, run)
	}
	record, err := json.Marshal(contentObject{"task_id": d.Task, "generation": d.Generation, "run_event_id": d.Event,
		"episode_key": a.EpisodeKey, "scene_key": a.SceneKey, "shot_key": a.TargetKey, "input_revision_id": a.Revision,
		"inputs": a.Inputs, "run_ref": run, "version_id": v.VersionID, "sha256": v.SHA256, "size": v.Size})
	if err != nil {
		return preparePlan{}, err
	}
	note := string(record)
	// Reserve the document write during normal preparation so workbench
	// protections and selection reconciliation see all three files. Fill
	// in the document only after the server has assigned both new file IDs.
	body := ""
	files := []FileUpdate{(*r.Changes.UpsertFiles)[0],
		{Path: recordPath, Role: "record", Text: &note, MIME: "application/json"},
		{ID: doc.File.ID, Path: doc.File.Path, Role: doc.File.Role, Text: &body, MIME: "application/json"}}
	r.Changes = &Changes{UpsertFiles: &files, RunRefs: &runs}
	plan, err := changed(m, r)
	if err != nil {
		return preparePlan{}, err
	}
	var mediaID string
	for _, f := range plan.Manifest.Files {
		if f.Content == v.ContentRef {
			mediaID = f.ID
		}
	}
	if mediaID == "" || len(plan.Writes) != 2 || plan.Writes[1].FileID != doc.File.ID || len(plan.Invalidated) != 0 {
		return preparePlan{}, ErrConflict
	}
	recordID := plan.Writes[0].FileID
	version := contentObject{"key": "take-" + v.VersionID, "label": fmt.Sprintf("原片 %d", len(listOf(shot["result_file_ids"]))+1),
		"purpose": "shot_video", "basis_revision_id": a.Revision, "change_note": "拍摄交回，待审看", "change_record_file_id": recordID,
		"generation_record_file_ids": []any{}, "review": contentObject{"state": "unreviewed"},
		"file_refs": []any{contentObject{"file_id": mediaID, "content_ref": v.ContentRef, "purpose": "video"}}}
	shot["versions"] = append(listOf(shot["versions"]), version)
	shot["result_file_ids"] = append(listOf(shot["result_file_ids"]), mediaID)
	if shot["run_ref"] == nil && len(listOf(shot["result_file_ids"])) == 1 {
		shot["run_ref"] = run
	}
	data, err := json.Marshal(root)
	if err != nil || len(data) > MaxManifestBytes {
		return preparePlan{}, ErrInvalid
	}
	plan.Writes[1].Text = string(data)
	return plan, nil
}
