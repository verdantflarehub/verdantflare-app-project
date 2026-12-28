package project

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type CrewTaskListRequest struct {
	IncludeProduction bool   `json:"include_production,omitempty"`
	ProjectID         string `json:"project_id"`
	Cursor            string `json:"cursor,omitempty"`
	Limit             int    `json:"limit,omitempty"`
}

type CrewTaskOpinionsRequest struct {
	ProjectID string `json:"project_id"`
	TaskID    string `json:"task_id"`
	Cursor    string `json:"cursor,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}

type CrewOpinionSummary struct {
	Note       string    `json:"note"`
	Generation string    `json:"generation"`
	CreatedAt  time.Time `json:"created_at"`
}

type CrewOpinionEvent struct {
	EventID    string    `json:"event_id"`
	Note       string    `json:"note"`
	Generation string    `json:"generation"`
	CreatedAt  time.Time `json:"created_at"`
}

type CrewTaskSummary struct {
	ShotKeys           []string            `json:"shot_keys,omitempty"`
	SelectionEvent     string              `json:"selection_event_id,omitempty"`
	InputsChanged      bool                `json:"inputs_changed,omitempty"`
	WaitOverdue        bool                `json:"wait_overdue,omitempty"`
	WaitingRun         *RunRef             `json:"waiting_run,omitempty"`
	InputFiles         []CrewFile          `json:"input_files,omitempty"`
	SelectedID         string              `json:"selected_event_id,omitempty"`
	SelectedFile       *CrewFile           `json:"selected_file,omitempty"`
	ProductionRevision string              `json:"production_revision_id,omitempty"`
	LastRevisionNote   string              `json:"last_revision_note,omitempty"`
	LastRevisionAt     *time.Time          `json:"last_revision_at,omitempty"`
	Stage              string              `json:"stage,omitempty"`
	Specialists        []string            `json:"specialists,omitempty"`
	EpisodeKey         string              `json:"episode_key,omitempty"`
	SceneKey           string              `json:"scene_key,omitempty"`
	Progress           string              `json:"progress,omitempty"`
	Updated            *time.Time          `json:"updated_at,omitempty"`
	CandidateID        string              `json:"candidate_event_id,omitempty"`
	CandidateFile      *CrewFile           `json:"candidate_file,omitempty"`
	Kind               string              `json:"kind,omitempty"`
	InputCount         *int                `json:"input_count,omitempty"`
	TimedOut           bool                `json:"timed_out,omitempty"`
	TaskID             string              `json:"task_id"`
	Phase              string              `json:"phase"`
	Brief              string              `json:"brief"`
	InputRevisionID    string              `json:"input_revision_id"`
	Generation         string              `json:"generation"`
	TargetKind         string              `json:"target_kind,omitempty"`
	TargetKey          string              `json:"target_key,omitempty"`
	Opinion            *CrewOpinionSummary `json:"opinion,omitempty"`
}

func (s *Service) CrewTaskList(ctx context.Context, p Principal, r CrewTaskListRequest) (any, error) {
	if !p.Valid() || !ValidID(r.ProjectID) || r.Cursor != "" && !ValidID(r.Cursor) || r.Limit < 0 || r.Limit > 100 {
		return nil, ErrInvalid
	}
	limit := r.Limit
	if limit == 0 {
		limit = 50
	}
	var role, head string
	err := s.db.QueryRow(ctx, `SELECT member.role,project.head_revision_id::text FROM studio.project_members member
		JOIN studio.projects project ON project.organization_id=member.organization_id AND project.project_id=member.project_id
		WHERE member.organization_id=$1 AND member.project_id=$2 AND member.subject_id=$3 AND NOT project.deleted`,
		p.OrganizationID, r.ProjectID, p.SubjectID).Scan(&role, &head)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !crewDirector(role) {
		return nil, ErrForbidden
	}
	if err != nil {
		return nil, err
	}
	var cursor any
	if r.Cursor != "" {
		cursor = r.Cursor
	}
	rows, err := s.db.Query(ctx, `SELECT task.task_id::text, task.state,
		last_opinion.note, last_opinion.generation::text, last_opinion.created_at,
        CASE WHEN $6::boolean THEN candidate.payload->'submission'->'file' END,
        clock_timestamp(), current_event.updated_at, current_event.progress, last_revision.note, last_revision.created_at
        FROM studio.project_crew_tasks task
        LEFT JOIN LATERAL (
          SELECT max(event.created_at) OVER () AS updated_at,
            CASE WHEN event.action='submit' AND event.payload->'submission'->>'kind'='progress' THEN left(event.payload->'submission'->>'note',512) END AS progress
          FROM studio.project_crew_events event
          WHERE $6::boolean AND event.organization_id=task.organization_id AND event.project_id=task.project_id
          AND event.task_id=task.task_id AND event.generation::text=task.state->>'generation'
          ORDER BY (event.action='submit' AND event.payload->'submission'->>'kind'='progress') DESC NULLS LAST, event.created_at DESC,event.event_id DESC LIMIT 1
        ) current_event ON true
        LEFT JOIN LATERAL (
          SELECT event.created_at, event.payload->'submission'->>'note' AS note
          FROM studio.project_crew_events event
          WHERE $6::boolean AND event.organization_id=task.organization_id AND event.project_id=task.project_id
          AND event.task_id=task.task_id AND event.generation::text=task.state->>'generation' AND event.action='revise'
          ORDER BY event.created_at DESC,event.event_id DESC LIMIT 1
        ) last_revision ON true
        LEFT JOIN studio.project_crew_events candidate ON candidate.organization_id=task.organization_id
          AND candidate.project_id=task.project_id AND candidate.task_id=task.task_id
          AND candidate.generation::text=task.state->>'generation'
          AND candidate.event_id::text=task.state->>'candidate_event_id'
		LEFT JOIN LATERAL (
		 SELECT event.payload->'submission'->>'note' AS note, event.generation, event.created_at
		 FROM studio.project_crew_events event
		 WHERE event.organization_id=task.organization_id AND event.project_id=task.project_id
		   AND event.task_id=task.task_id AND event.action='submit'
		   AND event.payload->'submission'->>'kind'='opinion'
		   -- A reassignment may reuse the task ID for a different shot.
		   -- Earlier advice only belongs to this summary if its dispatch
		   -- explicitly identifies the same target, including episode and scene.
		   AND (event.generation::text=task.state->>'generation' OR (NOT $6::boolean AND EXISTS (
		     SELECT 1 FROM studio.project_crew_events original
		     WHERE original.organization_id=event.organization_id AND original.project_id=event.project_id
		       AND original.task_id=event.task_id AND original.generation=event.generation
		       AND original.action IN ('dispatch','reassign')
		       AND original.payload#>>'{assignment,kind}'='craft'
		       AND original.payload#>>'{assignment,target_kind}' IS NOT DISTINCT FROM task.state#>>'{assignment,target_kind}'
		       AND original.payload#>>'{assignment,target_key}' IS NOT DISTINCT FROM task.state#>>'{assignment,target_key}'
		       AND original.payload#>>'{assignment,episode_key}' IS NOT DISTINCT FROM task.state#>>'{assignment,episode_key}'
		       AND original.payload#>>'{assignment,scene_key}' IS NOT DISTINCT FROM task.state#>>'{assignment,scene_key}'
		   )))
		 ORDER BY event.created_at DESC,event.event_id DESC LIMIT 1
		) last_opinion ON true
		WHERE task.organization_id=$1 AND task.project_id=$2
		  AND EXISTS (SELECT 1 FROM studio.project_members member
		    JOIN studio.projects project ON project.organization_id=member.organization_id AND project.project_id=member.project_id
		    WHERE member.organization_id=task.organization_id AND member.project_id=task.project_id
		      AND member.subject_id=$5 AND member.role IN ('owner','editor') AND NOT project.deleted)
		  AND (task.state->'assignment'->>'kind'='craft' OR ($6::boolean AND task.state->'assignment'->>'kind'='crew'))
		  AND ($3::uuid IS NULL OR task.task_id>$3::uuid)
		ORDER BY task.task_id LIMIT $4`, p.OrganizationID, r.ProjectID, cursor, limit+1, p.SubjectID, r.IncludeProduction)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]CrewTaskSummary, 0, limit)
	assignments := map[int]CrewAssignment{}
	waits := map[int]RunRef{}
	for rows.Next() {
		var id string
		var state CrewState
		var note, generation *string
		var created *time.Time
		var file *CrewFile
		var now time.Time
		var updated *time.Time
		var progress, revisionNote *string
		var revisionAt *time.Time
		if err = rows.Scan(&id, &state, &note, &generation, &created, &file, &now, &updated, &progress, &revisionNote, &revisionAt); err != nil {
			return nil, err
		}
		item := CrewTaskSummary{TaskID: id, Phase: state.Phase, Brief: state.Assignment.Brief,
			InputRevisionID: state.Assignment.Revision, Generation: state.Generation,
			TargetKind: state.Assignment.TargetKind, TargetKey: state.Assignment.TargetKey}
		if r.IncludeProduction {
			item.ShotKeys = state.Assignment.ShotKeys
			item.Stage, item.Specialists = state.Assignment.Stage, state.Assignment.Specialists
			item.EpisodeKey, item.SceneKey = state.Assignment.EpisodeKey, state.Assignment.SceneKey
			item.Updated = updated
			if state.Phase == "waiting_external" && state.Wait != nil {
				wait := state.Wait
				item.WaitOverdue = state.waitOverdue(now)
				if wait.Service != "" && wait.Run != "" {
					waits[len(items)] = RunRef{ServiceID: wait.Service, RunID: wait.Run}
					assignments[len(items)] = state.Assignment
				}
			}
			if revisionNote != nil && revisionAt != nil && state.Assignment.Kind == "crew" {
				item.LastRevisionNote, item.LastRevisionAt = *revisionNote, revisionAt
			}
			if len(state.Assignment.Inputs) > 0 || state.Assignment.Kind == "crew" && state.Assignment.shotJob() {
				assignments[len(items)] = state.Assignment
			}
			if progress != nil {
				item.Progress = *progress
			}
			inputs := len(state.Assignment.Inputs)
			item.Kind, item.InputCount = state.Assignment.Kind, &inputs
			item.TimedOut = (state.Phase == "working" || state.Phase == "assigned" || state.Phase == "waiting_human") && state.remaining(now) == 0
			item.bindWorkFile(state, file)
		}
		if note != nil && generation != nil && created != nil && (!r.IncludeProduction || *generation == state.Generation) {
			item.Opinion = &CrewOpinionSummary{Note: *note, Generation: *generation, CreatedAt: *created}
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	next := ""
	if r.IncludeProduction {
		limit = productionLimit(items, limit)
	}
	if len(items) > limit {
		items = items[:limit]
		next = items[len(items)-1].TaskID
	}
	if len(assignments) > 0 {
		m, _, e := revision(ctx, s.db, p.OrganizationID, r.ProjectID, head)
		if e != nil {
			return nil, e
		}
		versions := crewFileVersions(m)
		registered := map[RunRef]int{}
		if len(waits) > 0 {
			for _, ref := range m.RunRefs {
				registered[ref]++
			}
		}
		var check crewInputCheck
		for i, a := range assignments {
			if i >= len(items) {
				continue
			}
			item := &items[i]
			verify := check.current
			if item.Phase == "selected" {
				verify = check.selectedTake
			}
			current, e := verify(s, ctx, s.db, p, a, head, m)
			if e != nil {
				return nil, e
			}
			if a.TargetKind == "shot_range" && item.Phase == "selected" {
				item.InputsChanged = !current || !a.matchesProductionHead(head, versions)
				item.ProductionRevision = head
				if item.SelectedFile == nil || !versions.contains([]CrewFile{*item.SelectedFile}) {
					item.SelectedFile = nil
				}
				if !item.InputsChanged {
					item.bindInputs(a, head, versions)
				}
				continue
			}
			if !current {
				item.CandidateID, item.CandidateFile = "", nil
				item.SelectedID, item.SelectedFile = "", nil
				continue
			}
			item.bindInputs(a, head, versions)
			if ref, waiting := waits[i]; waiting {
				item.bindWaitingRun(ref, registered, head, a, versions)
			}
			if a.Kind != "crew" || !a.shotJob() {
				continue
			}
			if a.matchesProductionHead(head, versions) && (item.CandidateFile == nil || versions.contains([]CrewFile{*item.CandidateFile})) &&
				(item.Phase != "selected" || item.SelectedFile != nil && versions.contains([]CrewFile{*item.SelectedFile})) {
				item.ProductionRevision = head
			} else {
				item.CandidateID, item.CandidateFile = "", nil
				item.SelectedID, item.SelectedFile = "", nil
			}
		}
	}
	out := map[string]any{"items": items, "next_cursor": next}
	if r.IncludeProduction {
		out["project_id"] = r.ProjectID
		out["head_revision_id"] = head
	}
	return out, nil
}

func (s *Service) CrewTaskOpinions(ctx context.Context, p Principal, r CrewTaskOpinionsRequest) (any, error) {
	if !p.Valid() || !ValidID(r.ProjectID) || !ValidID(r.TaskID) || r.Cursor != "" && !ValidID(r.Cursor) || r.Limit < 0 || r.Limit > 100 {
		return nil, ErrInvalid
	}
	limit := r.Limit
	if limit == 0 {
		limit = 50
	}
	var role string
	err := s.db.QueryRow(ctx, `SELECT member.role FROM studio.project_members member
		JOIN studio.projects project ON project.organization_id=member.organization_id AND project.project_id=member.project_id
		WHERE member.organization_id=$1 AND member.project_id=$2 AND member.subject_id=$3 AND NOT project.deleted`,
		p.OrganizationID, r.ProjectID, p.SubjectID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !crewDirector(role) {
		return nil, ErrForbidden
	}
	if err != nil {
		return nil, err
	}
	var cursor any
	if r.Cursor != "" {
		cursor = r.Cursor
	}
	rows, err := s.db.Query(ctx, `SELECT event.event_id::text, event.payload->'submission'->>'note', event.generation::text, event.created_at
		FROM studio.project_crew_events event
		JOIN studio.project_crew_tasks task ON task.organization_id=event.organization_id AND task.project_id=event.project_id AND task.task_id=event.task_id
		WHERE event.organization_id=$1 AND event.project_id=$2 AND event.task_id=$3
		  AND EXISTS (SELECT 1 FROM studio.project_members member
		    JOIN studio.projects project ON project.organization_id=member.organization_id AND project.project_id=member.project_id
		    WHERE member.organization_id=task.organization_id AND member.project_id=task.project_id
		      AND member.subject_id=$6 AND member.role IN ('owner','editor') AND NOT project.deleted)
		  AND task.state->'assignment'->>'kind'='craft'
		  AND event.action='submit' AND event.payload->'submission'->>'kind'='opinion'
		  AND ($4::uuid IS NULL OR event.event_id<$4::uuid)
		ORDER BY event.event_id DESC LIMIT $5`, p.OrganizationID, r.ProjectID, r.TaskID, cursor, limit+1, p.SubjectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]CrewOpinionEvent, 0, limit)
	for rows.Next() {
		var item CrewOpinionEvent
		if err = rows.Scan(&item.EventID, &item.Note, &item.Generation, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		next = items[len(items)-1].EventID
	}
	return map[string]any{"items": items, "next_cursor": next}, nil
}

func (item *CrewTaskSummary) bindWorkFile(state CrewState, file *CrewFile) {
	if item.TimedOut || state.Assignment.Kind != "crew" || !state.Assignment.shotJob() ||
		state.QC == "" || state.Candidate == "" || file == nil {
		return
	}
	// Return only the version binding, not a worker-provided purpose string.
	fixed := &CrewFile{FileID: file.FileID, VersionID: file.VersionID}
	if state.Phase == "selected" && state.Selected == state.Candidate {
		item.SelectedID, item.SelectedFile = state.Selected, fixed
		if state.Assignment.TargetKind == "shot_range" {
			item.SelectionEvent = state.SelectionEvent
		}
	} else if (state.Phase == "waiting_human" || state.Phase == "working") && state.Selected == "" {
		item.CandidateID, item.CandidateFile = state.Candidate, fixed
	}
}

// Keep the existing task cursor and stop only between complete assignments.
func productionLimit(items []CrewTaskSummary, limit int) int {
	remaining := 512
	for i, item := range items {
		if i == limit {
			break
		}
		if item.InputCount == nil {
			continue
		}
		remaining -= *item.InputCount
		if remaining < 0 && i > 0 {
			return i
		}
	}
	return limit
}

func (state CrewState) waitOverdue(now time.Time) bool {
	return state.Phase == "waiting_external" && state.Wait != nil &&
		!state.Wait.Deadline.IsZero() && !now.Before(state.Wait.Deadline)
}

// A wait is a worker report. Only expose a task link when the current
// manifest independently confirms its service and run.
func (item *CrewTaskSummary) bindWaitingRun(ref RunRef, registered map[RunRef]int, head string, a CrewAssignment, versions crewVersions) {
	if item.Phase != "waiting_external" || item.Generation == "" || head == "" || registered[ref] != 1 ||
		!versions.contains(a.Inputs) || a.Revision != head && !a.matchesProductionHead(head, versions) {
		return
	}
	switch ref.ServiceID {
	case "image", "video", "music", "speech":
		item.WaitingRun = &ref
	}
}

func (item *CrewTaskSummary) bindInputs(a CrewAssignment, head string, versions crewVersions) {
	item.InputFiles = nil
	if head == "" || len(a.Inputs) > 128 || !versions.contains(a.Inputs) ||
		(a.Revision != head && !a.matchesProductionHead(head, versions)) {
		return
	}
	for _, v := range a.Inputs {
		item.InputFiles = append(item.InputFiles, CrewFile{FileID: v.FileID, VersionID: v.VersionID})
	}
}
