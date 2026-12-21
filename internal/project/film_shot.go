package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
)

type filmFrame struct {
	Image    string     `json:"image_task_id"`
	Ref      ContentRef `json:"content_ref"`
	Hash     string     `json:"sha256"`
	Import   string     `json:"import_id"`
	Artifact string     `json:"artifact_id"`
}
type filmBeat struct {
	ID     string `json:"id"`
	Start  int    `json:"start"`
	End    int    `json:"end"`
	Action string `json:"action"`
}
type filmShot struct {
	Schema      string         `json:"schema_version"`
	ShotID      string         `json:"shot_id"`
	Intent      string         `json:"intent"`
	Frame       filmFrame      `json:"frame"`
	Composition string         `json:"composition"`
	Movement    string         `json:"movement"`
	Beats       []filmBeat     `json:"beats"`
	Decisions   []filmDecision `json:"decisions,omitempty"`
}
type filmApply struct {
	Project   string    `json:"project_id"`
	Expected  string    `json:"expected_revision_id"`
	Operation string    `json:"operation_id"`
	Action    string    `json:"action"`
	Parent    string    `json:"parent,omitempty"`
	Shot      *filmShot `json:"shot,omitempty"`
	Reason    string    `json:"reason"`
	Hash      string    `json:"input_digest,omitempty"`
}
type filmRead struct {
	Project string `json:"project_id"`
}
type filmState struct {
	Draft    string         `json:"draft_id"`
	Parent   string         `json:"parent,omitempty"`
	Version  string         `json:"skill_version"`
	Phase    string         `json:"phase"`
	Shot     filmShot       `json:"shot"`
	Used     []filmUsage    `json:"used"`
	Request  map[string]any `json:"request"`
	Digest   string         `json:"input_digest"`
	Reason   string         `json:"reason"`
	Approval string         `json:"approval,omitempty"`
	Attempt  string         `json:"attempt,omitempty"`
	Task     string         `json:"task_id,omitempty"`
	Media    *ContentRef    `json:"media,omitempty"`
	File     string         `json:"file_id,omitempty"`
}
type filmResult struct {
	Project  string     `json:"project_id"`
	Revision string     `json:"revision"`
	State    *filmState `json:"production"`
}

var filmKey = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
var filmSHA = regexp.MustCompile(`^[0-9a-f]{64}$`)

func compileNature(project, draft string, s filmShot) (map[string]any, error) {
	f := s.Frame
	if s.Schema != "vf.shot.nature/1" || !filmKey.MatchString(s.ShotID) || !validText(s.Intent) || !validText(s.Composition) || !validText(s.Movement) || len(s.Beats) == 0 || len(s.Beats) > 6 ||
		!f.Ref.Valid() || !filmSHA.MatchString(f.Hash) || !filmKey.MatchString(f.Image) || !filmKey.MatchString(f.Import) || !filmKey.MatchString(f.Artifact) ||
		!strings.HasPrefix(f.Import, "imp_") || !strings.HasPrefix(f.Artifact, "art_") {
		return nil, ErrInvalid
	}
	cursor := 0
	parts := []string{s.Composition, s.Movement}
	for i, b := range s.Beats {
		if b.ID != fmt.Sprintf("B%d", i+1) || b.Start != cursor || b.End <= cursor || b.End > 144 || !validText(b.Action) {
			return nil, ErrInvalid
		}
		parts = append(parts, b.Action)
		cursor = b.End
	}
	prompt := strings.Join(parts, " ")
	if cursor != 144 || len(prompt) > 2500 || strings.ContainsAny(prompt, "<>`\r\n") || strings.Contains(prompt, "://") {
		return nil, ErrInvalid
	}
	// A locked shot and a follow move cannot be delivered simultaneously.
	lower := strings.ToLower(prompt)
	locked := strings.Contains(lower, "locked camera") || strings.Contains(lower, "fixed camera") || strings.Contains(prompt, "固定机位")
	if locked && (strings.Contains(lower, "tilt down") || strings.Contains(lower, "camera follows") || strings.Contains(prompt, "向下跟拍")) {
		return nil, ErrInvalid
	}
	return map[string]any{"project_id": project, "idempotency_key": "film-" + draft, "route": "h3-singularity", "quality_profile": "du-0", "mode": "reference_to_video", "model": "minimax-h3-ref2va", "aspect_ratio": "16:9", "image_guidance": "first_frame", "duration_seconds": 6, "prompt": "<Picture 1> " + prompt, "references": map[string]any{"images": []any{map[string]string{"artifact_id": f.Artifact, "purpose": "first frame"}}}}, nil
}
func makeFilm(p Principal, key string, r filmApply, prior *filmState) (filmState, error) {
	if !validText(r.Reason) || !ValidID(r.Operation) || !ValidID(r.Expected) || !ValidID(r.Project) {
		return filmState{}, ErrInvalid
	}
	switch r.Action {
	case "draft":
		if r.Shot == nil || r.Hash != "" || (prior == nil && r.Parent != "") {
			return filmState{}, ErrInvalid
		}
		if prior != nil && (r.Parent != prior.Draft || prior.Phase == "approved" || prior.Phase == "submitted" || prior.Shot.ShotID != r.Shot.ShotID || prior.Shot.Frame != r.Shot.Frame) {
			return filmState{}, ErrConflict
		}
		request, err := compileNature(r.Project, r.Operation, *r.Shot)
		if err != nil {
			return filmState{}, err
		}
		usage, err := usageFor(key, p, r)
		if err != nil {
			return filmState{}, err
		}
		shot := *r.Shot
		shot.Decisions = nil
		state := filmState{Draft: r.Operation, Parent: r.Parent, Version: filmIndex.Version, Phase: "preview", Shot: shot, Used: usage, Request: request, Reason: r.Reason}
		state.Digest, err = digest(state)
		return state, err
	case "approve":
		if prior == nil || prior.Phase != "preview" || prior.Digest != r.Hash || r.Shot != nil || r.Parent != "" || prior.Version != filmIndex.Version {
			return filmState{}, ErrConflict
		}
		st := *prior
		st.Phase = "approved"
		st.Approval = r.Reason
		st.Attempt = r.Operation
		return st, nil
	}
	return filmState{}, ErrInvalid
}

// Only server-written preparation data establishes a state, never a project text file.
func (s *Service) currentFilm(ctx context.Context, p Principal, id string) (filmResult, error) {
	if !ValidID(id) {
		return filmResult{}, ErrInvalid
	}
	o, e := s.Open(ctx, p, id, "")
	if e != nil {
		return filmResult{}, e
	}
	if o.Manifest.Category != "creative_video" {
		return filmResult{}, ErrUnsupported
	}
	result := filmResult{Project: id, Revision: o.HeadRevisionID}
	var data []byte
	e = s.db.QueryRow(ctx, `SELECT plan->'film' FROM studio.project_commits WHERE organization_id=$1 AND project_id=$2 AND revision_id=$3 AND state='committed' AND plan ? 'film'`, p.OrganizationID, id, o.HeadRevisionID).Scan(&data)
	if errors.Is(e, pgx.ErrNoRows) {
		for _, f := range o.Manifest.Files {
			if strings.HasPrefix(f.Path, "Production/") {
				return filmResult{}, ErrConflict
			}
		}
		if len(o.Manifest.DomainDocuments) > 0 {
			return filmResult{}, ErrConflict
		}
		return result, nil
	}
	if e != nil {
		return filmResult{}, e
	}
	if json.Unmarshal(data, &result.State) != nil || result.State == nil {
		return filmResult{}, ErrDependency
	}
	return result, nil
}
func filmOperation(s *Service, ctx context.Context, p Principal, op filmApply, key string) (any, error) {
	if !ValidID(op.Operation) || !ValidID(op.Expected) || !ValidID(op.Project) {
		return nil, ErrInvalid
	}
	if e := writable(ctx, s.db, p, op.Project); e != nil {
		return nil, e
	}
	if replay, e := s.filmReplay(ctx, p, op.Project, op.Operation, op); replay != nil || e != nil {
		return replay, e
	}
	cur, e := s.currentFilm(ctx, p, op.Project)
	if e != nil {
		return nil, e
	}
	if cur.Revision != op.Expected {
		return nil, ErrConflict
	}
	st, e := makeFilm(p, key, op, cur.State)
	if e != nil {
		return nil, e
	}
	if op.Action == "draft" {
		f := st.Shot.Frame
		meta, e := s.content.Metadata(ctx, p, f.Ref, Access{})
		if e != nil {
			return nil, e
		}
		if meta.Source.Kind != "task_output" || meta.Source.ProjectID != op.Project || meta.Source.ServiceID != "image" || meta.Source.RunID != f.Image || meta.OrganizationID != p.OrganizationID || meta.SHA256 != f.Hash || meta.ContentRef != f.Ref || !strings.HasPrefix(meta.MIME, "image/") {
			return nil, ErrForbidden
		}
	}
	return s.saveFilm(ctx, p, op.Project, op.Expected, op.Operation, op, st)
}
