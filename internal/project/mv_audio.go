package project

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
)

// This is a Dashboard-only human decision. project.commit cannot author a
// source_work extension or turn an ordinary document update into a switch.
type mvAudioChange struct {
	ProjectID string `json:"project_id"`
	Object    string `json:"object"`
	From      string `json:"from_revision_id"`
	To        string `json:"to_revision_id"`
}
type mvAudioRequest struct {
	ProjectID          string `json:"project_id"`
	ExpectedRevisionID string `json:"expected_revision_id"`
	CommitID           string `json:"commit_id"`
	Changes            struct {
		Audio *mvAudioChange `json:"set_mv_audio"`
	} `json:"changes"`
}

func (s *Service) dashboardMVAudio(ctx context.Context, p Principal, r mvAudioRequest) (Result, error) {
	if p.ReviewOrigin != "human_interactive" {
		return Result{}, ErrForbidden
	}
	a := r.Changes.Audio
	if a == nil || !ValidID(a.ProjectID) || a.ProjectID == r.ProjectID || !ValidID(a.From) || !ValidID(a.To) || a.From == a.To || !workObject.MatchString(a.Object) {
		return Result{}, ErrInvalid
	}
	req := CommitRequest{ProjectID: r.ProjectID, ExpectedRevisionID: r.ExpectedRevisionID, CommitID: r.CommitID}
	return s.commitPrepared(ctx, p, req, r, false, func(m Manifest, _ CommitRequest) (preparePlan, error) {
		if !a.matches(m) {
			return preparePlan{}, ErrConflict
		}
		return preparePlan{Manifest: m, MVAudio: a}, nil
	})
}

func (a mvAudioChange) matches(m Manifest) bool {
	var ref SourceWork
	return m.Category == "creative_video" && string(m.Extensions[productionFormatKey]) == `"mv"` &&
		json.Unmarshal(m.Extensions[sourceWorkKey], &ref) == nil && ref == (SourceWork{ProjectID: a.ProjectID, RevisionID: a.From, Object: a.Object})
}

// Resolve both sides from immutable selections, never from caller-supplied
// media or the current head of another song.
func (a mvAudioChange) selected(m Manifest, rev string) (contentObject, error) {
	if m.ProjectID != a.ProjectID {
		return nil, ErrInvalid
	}
	return selectedSongAudio(m, rev, a.Object)
}

func selectedSongAudio(m Manifest, rev, object string) (contentObject, error) {
	if m.Category != "music" {
		return nil, ErrInvalid
	}
	board, err := readWorkbench(m)
	if err != nil {
		return nil, err
	}
	field := board[object]["selected"]
	if !field.Human || !ValidID(field.Value) || !ValidID(field.FileVersion) {
		return nil, ErrInvalid
	}
	for _, f := range m.Files {
		if f.ID == field.Value && f.Content.Valid() && f.Content.VersionID == field.FileVersion {
			return contentObject{"kind": "project_file", "project_id": m.ProjectID, "revision_id": rev, "file_id": f.ID, "content_ref": contentObject{"store_id": f.Content.StoreID, "artifact_id": f.Content.ArtifactID, "version_id": f.Content.VersionID}}, nil
		}
	}
	return nil, ErrInvalid
}

func replaceBriefAudio(data []byte, before, after contentObject) (string, error) {
	var root contentObject
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if d.Decode(&root) != nil || root["category"] != "creative_video" {
		return "", ErrInvalid
	}
	work := objectOf(root["creative_video"])
	old := objectOf(work["music_source"])
	if old == nil || creativeMusicRightKey(old) != creativeMusicRightKey(before) {
		return "", ErrInvalid
	}
	work["music_source"] = after
	raw, err := json.Marshal(root)
	if err != nil || len(raw) > MaxManifestBytes {
		return "", ErrInvalid
	}
	return string(raw), nil
}

func (s *Service) executeMVAudio(ctx context.Context, p Principal, c *commitRecord) error {
	a := c.Plan.MVAudio
	if a == nil {
		return nil
	}
	if _, err := role(ctx, s.db, p, a.ProjectID); err != nil {
		return err
	}
	load := func(id string) (contentObject, error) {
		origin, _, err := revision(ctx, s.db, p.OrganizationID, a.ProjectID, id)
		if err != nil {
			return nil, err
		}
		src, err := a.selected(origin, id)
		if err != nil {
			return nil, err
		}
		return src, s.checkCreativeMusicSource(ctx, p, c.Plan.Manifest, src, true)
	}
	before, err := load(a.From)
	if err != nil {
		return err
	}
	after, err := load(a.To)
	if err != nil {
		return err
	}
	if contentEqual(before["content_ref"], after["content_ref"]) {
		return ErrInvalid
	}
	// A retry rechecks access but reuses all prepared Artifact write IDs.
	if c.Plan.ManifestWriteID != "" {
		return nil
	}
	m := c.Plan.Manifest
	if !a.matches(m) {
		return ErrInvalid
	}
	req := CommitRequest{ProjectID: c.ProjectID, ExpectedRevisionID: c.Expected, CommitID: c.CommitID, Changes: &Changes{}}
	for _, doc := range m.DomainDocuments {
		if doc.Type != "project-content" {
			continue
		}
		for _, f := range m.Files {
			if f.ID != doc.FileID {
				continue
			}
			data, err := s.content.Read(ctx, p, f.Content, Access{ProjectID: c.ProjectID, RevisionID: c.Expected}, MaxManifestBytes)
			if err != nil {
				return err
			}
			text, err := replaceBriefAudio(data, before, after)
			if err != nil {
				return err
			}
			req.Changes.UpsertFiles = &[]FileUpdate{{ID: f.ID, Path: f.Path, Role: f.Role, MIME: "application/json", Text: &text}}
		}
		if req.Changes.UpsertFiles == nil {
			return ErrInvalid
		}
	}
	plan, err := changedWithInlineLimit(m, req, MaxManifestBytes)
	if err != nil {
		return err
	}
	if err = pinLegacyMix(&plan.Manifest, a.From); err != nil {
		return err
	}
	plan.Manifest.Extensions[sourceWorkKey], err = json.Marshal(SourceWork{ProjectID: a.ProjectID, RevisionID: a.To, Object: a.Object})
	if err != nil {
		return err
	}
	plan.Operation = c.Plan.Operation
	plan.MVAudio = a
	c.Plan = plan
	return s.savePlan(ctx, p, *c)
}

// Before switching was possible the song was immutable, so verified
// candidates stored only the shot inputs. Pin those to the old mix once,
// without rewriting the original revision or rebinding a prior switch.
func pinLegacyMix(m *Manifest, from string) error {
	board, err := readWorkbench(*m)
	if err != nil {
		return err
	}
	changed := false
	for _, row := range board {
		separators := strings.Count(generationInputs(m.Category, row), "|")
		for version, stamp := range row["generation"].CandidateInputs {
			if stamp != "" && strings.Count(stamp, "|") == separators {
				row["generation"].CandidateInputs[version] = stamp + "|" + from
				changed = true
			}
		}
	}
	if changed {
		m.Extensions[workbenchKey], err = json.Marshal(board)
	}
	return err
}

// Both links need read access through publication, including on recovery.
// Only an MV comparison requires the new selection to still be current.
func (plan *preparePlan) lockMusicSource(ctx context.Context, tx pgx.Tx, p Principal) error {
	id, expected := plan.ScoreProject, ""
	if a := plan.MVAudio; a != nil {
		id, expected = a.ProjectID, a.To
	}
	if id == "" {
		return nil
	}
	var head string
	err := tx.QueryRow(ctx, `SELECT p.head_revision_id::text FROM studio.project_members m JOIN studio.projects p USING(organization_id,project_id)
 WHERE p.organization_id=$1 AND p.project_id=$2 AND m.subject_id=$3 AND NOT p.deleted FOR SHARE OF p,m`, p.OrganizationID, id, p.SubjectID).Scan(&head)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	if expected != "" && head != expected {
		return ErrConflict
	}
	return nil
}
