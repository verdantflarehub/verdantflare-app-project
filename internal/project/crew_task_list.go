package project

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type CrewTaskListRequest struct {
	ProjectID string `json:"project_id"`
	Cursor    string `json:"cursor,omitempty"`
	Limit     int    `json:"limit,omitempty"`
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
	TaskID          string              `json:"task_id"`
	Phase           string              `json:"phase"`
	Brief           string              `json:"brief"`
	InputRevisionID string              `json:"input_revision_id"`
	Generation      string              `json:"generation"`
	TargetKind      string              `json:"target_kind,omitempty"`
	TargetKey       string              `json:"target_key,omitempty"`
	Opinion         *CrewOpinionSummary `json:"opinion,omitempty"`
}

func (s *Service) CrewTaskList(ctx context.Context, p Principal, r CrewTaskListRequest) (any, error) {
	if !p.Valid() || !ValidID(r.ProjectID) || r.Cursor != "" && !ValidID(r.Cursor) || r.Limit < 0 || r.Limit > 100 {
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
	rows, err := s.db.Query(ctx, `SELECT task.task_id::text, task.state,
		last_opinion.note, last_opinion.generation::text, last_opinion.created_at
		FROM studio.project_crew_tasks task
		LEFT JOIN LATERAL (
		 SELECT event.payload->'submission'->>'note' AS note, event.generation, event.created_at
		 FROM studio.project_crew_events event
		 WHERE event.organization_id=task.organization_id AND event.project_id=task.project_id
		   AND event.task_id=task.task_id AND event.action='submit'
		   AND event.payload->'submission'->>'kind'='opinion'
		 ORDER BY event.created_at DESC,event.event_id DESC LIMIT 1
		) last_opinion ON true
		WHERE task.organization_id=$1 AND task.project_id=$2
		  AND EXISTS (SELECT 1 FROM studio.project_members member
		    JOIN studio.projects project ON project.organization_id=member.organization_id AND project.project_id=member.project_id
		    WHERE member.organization_id=task.organization_id AND member.project_id=task.project_id
		      AND member.subject_id=$5 AND member.role IN ('owner','editor') AND NOT project.deleted)
		  AND task.state->'assignment'->>'kind'='craft'
		  AND ($3::uuid IS NULL OR task.task_id>$3::uuid)
		ORDER BY task.task_id LIMIT $4`, p.OrganizationID, r.ProjectID, cursor, limit+1, p.SubjectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]CrewTaskSummary, 0, limit)
	for rows.Next() {
		var id string
		var state CrewState
		var note, generation *string
		var created *time.Time
		if err = rows.Scan(&id, &state, &note, &generation, &created); err != nil {
			return nil, err
		}
		item := CrewTaskSummary{TaskID: id, Phase: state.Phase, Brief: state.Assignment.Brief,
			InputRevisionID: state.Assignment.Revision, Generation: state.Generation,
			TargetKind: state.Assignment.TargetKind, TargetKey: state.Assignment.TargetKey}
		if note != nil && generation != nil && created != nil {
			item.Opinion = &CrewOpinionSummary{Note: *note, Generation: *generation, CreatedAt: *created}
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		next = items[len(items)-1].TaskID
	}
	return map[string]any{"items": items, "next_cursor": next}, nil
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
