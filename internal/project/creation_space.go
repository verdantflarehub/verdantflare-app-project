package project

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// EnableCreationSpace is set once at startup, after every replica can enforce
// isolation. Turning it off leaves lookup and recovery of existing spaces intact.
func (s *Service) EnableCreationSpace(enabled bool) {
	s.creationEnabled = enabled
}

type creationSpaceRequest struct {
	Action string              `json:"action"`
	Audio  *personalAudioInput `json:"audio,omitempty"`
}

type creationSpaceResult struct {
	State     string `json:"state"`
	ProjectID string `json:"project_id,omitempty"`
}

type spaceRecord struct {
	project, commit string
	ready           bool
}

func findCreationSpace(ctx context.Context, q queryer, p Principal) (spaceRecord, error) {
	var record spaceRecord
	var valid bool
	err := q.QueryRow(ctx, `
		SELECT p.project_id::text, c.commit_id::text, p.head_revision_id IS NOT NULL,
			NOT p.deleted AND EXISTS (SELECT 1 FROM studio.project_members m
				WHERE m.project_id=p.project_id AND m.organization_id=p.organization_id
				AND m.subject_id=p.owner_id AND m.role='owner')
		FROM studio.projects p LEFT JOIN studio.project_create_requests c
		  ON c.organization_id=p.organization_id AND c.project_id=p.project_id AND c.subject_id=p.owner_id
		WHERE p.organization_id=$1 AND p.owner_id=$2 AND p.creation_space`,
		p.OrganizationID, p.SubjectID).Scan(&record.project, &record.commit, &record.ready, &valid)
	if errors.Is(err, pgx.ErrNoRows) {
		return spaceRecord{}, nil
	}
	if err != nil {
		return spaceRecord{}, err
	}
	if !valid {
		return spaceRecord{}, ErrForbidden
	}
	return record, nil
}

func requireOrdinaryProject(ctx context.Context, q queryer, p Principal, id string) error {
	var space bool
	err := q.QueryRow(ctx, "SELECT creation_space FROM studio.projects WHERE organization_id=$1 AND project_id=$2", p.OrganizationID, id).Scan(&space)
	if errors.Is(err, pgx.ErrNoRows) || space {
		return ErrForbidden
	}
	return err
}

func (s *Service) creationSpace(ctx context.Context, p Principal, req creationSpaceRequest) (creationSpaceResult, error) {
	if !p.Valid() {
		return creationSpaceResult{}, ErrForbidden
	}
	if req.Action == "register_audio" && req.Audio != nil {
		return s.registerPersonalAudio(ctx, p, *req.Audio)
	}
	if req.Audio != nil || (req.Action != "lookup" && req.Action != "ensure") {
		return creationSpaceResult{}, ErrInvalid
	}
	record, err := findCreationSpace(ctx, s.db, p)
	if err != nil {
		return creationSpaceResult{}, err
	}
	if record.ready {
		return creationSpaceResult{State: "ready", ProjectID: record.project}, nil
	}
	if req.Action == "lookup" {
		if record.project == "" {
			return creationSpaceResult{State: "absent"}, nil
		}
		return creationSpaceResult{State: "preparing"}, nil
	}
	if record.project == "" && !s.creationEnabled {
		return creationSpaceResult{}, ErrNotReady
	}
	// No caller-selected owner, group, project metadata or creation key.
	r := CreateRequest{CommitID: newID(), Name: "我的创作", Category: "media_creation", EntryPath: "creation.md", EntryText: "# 我的创作\n"}
	res, err := s.createProject(ctx, p, r, &createDiagnostic{}, true)
	if err != nil {
		return creationSpaceResult{}, err
	}
	return creationSpaceResult{State: "ready", ProjectID: res.ProjectID}, nil
}
