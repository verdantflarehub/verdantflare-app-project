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
	Ref      ContentRef `json:"content_ref,omitzero"`
	Hash     string     `json:"sha256"`
	Import   string     `json:"import_id,omitempty"`
	Artifact string     `json:"artifact_id"`
}
type filmBeat struct {
	ID     string `json:"id"`
	Start  int    `json:"start"`
	End    int    `json:"end"`
	Action string `json:"action"`
}
type filmStartCheck struct {
	State      string `json:"state"`
	Compatible bool   `json:"compatible"`
}
type filmShot struct {
	Duration    int             `json:"duration_seconds,omitempty"`
	Check       *filmStartCheck `json:"start_check,omitempty"`
	Schema      string          `json:"schema_version"`
	ShotID      string          `json:"shot_id"`
	Intent      string          `json:"intent"`
	Frame       filmFrame       `json:"frame,omitzero"`
	Composition string          `json:"composition"`
	Movement    string          `json:"movement"`
	Beats       []filmBeat      `json:"beats"`
	Decisions   []filmDecision  `json:"decisions,omitempty"`
}
type filmApply struct {
	DramaClips   []dramaClip   `json:"drama_clips,omitempty"`
	TargetFrames int           `json:"target_frames,omitempty"`
	Director     *filmDecision `json:"director_review,omitempty"`
	Sequence     *filmSequence `json:"sequence,omitempty"`
	Clips        []filmClip    `json:"clips,omitempty"`
	Edit         *filmDecision `json:"edit_decision,omitempty"`
	Project      string        `json:"project_id"`
	Expected     string        `json:"expected_revision_id"`
	Operation    string        `json:"operation_id"`
	Action       string        `json:"action"`
	Parent       string        `json:"parent,omitempty"`
	Shot         *filmShot     `json:"shot,omitempty"`
	Reason       string        `json:"reason"`
	Hash         string        `json:"input_digest,omitempty"`
	Receipt      string        `json:"rehearsal_receipt,omitempty"`
}
type filmRead struct {
	Project string `json:"project_id"`
}
type filmState struct {
	Sequence *filmSequence  `json:"sequence,omitempty"`
	Takes    []filmTake     `json:"takes,omitempty"`
	Cut      *filmCut       `json:"cut,omitempty"`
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
var cameraTravel = regexp.MustCompile(`推近|后拉|拉远|环绕拍摄|镜头向.{0,3}移动|镜头后退`)
var filmSHA = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (s filmShot) seconds() int {
	if s.Duration == 0 {
		return 6
	} // historical previews have no duration property
	return s.Duration
}
func naturePrompt(s filmShot) (string, error) {
	if s.Schema != "vf.shot.nature/1" || !filmKey.MatchString(s.ShotID) || !validText(s.Intent) || !validText(s.Composition) || !validText(s.Movement) || len(s.Beats) == 0 || len(s.Beats) > 6 || s.seconds() < 4 || s.seconds() > 15 {
		return "", ErrInvalid
	}
	frames := 24 * s.seconds()
	cursor := 0
	parts := []string{s.Composition, s.Movement}
	for i, b := range s.Beats {
		if b.ID != fmt.Sprintf("B%d", i+1) || b.Start != cursor || b.End <= cursor || b.End > frames || !validText(b.Action) {
			return "", ErrInvalid
		}
		parts = append(parts, b.Action)
		cursor = b.End
	}
	prompt := strings.Join(parts, " ")
	if cursor != frames || len(prompt) > 2500 || strings.ContainsAny(prompt, "<>`\r\n") || strings.Contains(prompt, "://") {
		return "", ErrInvalid
	}
	// A locked shot and a follow move cannot be delivered simultaneously.
	lower := strings.ToLower(prompt)
	locked := strings.Contains(lower, "locked camera") || strings.Contains(lower, "fixed camera") || noMove.MatchString(prompt)
	if locked && (strings.Contains(lower, "tilt down") || strings.Contains(lower, "camera follows") || strings.Contains(prompt, "向下跟拍") || matchesChange(cameraTravel, filmPositive(s.Movement))) {
		return "", ErrInvalid
	}
	return prompt, nil
}
func compileNature(project, draft string, s filmShot) (map[string]any, error) {
	f := s.Frame
	legacy := filmKey.MatchString(f.Import) && filmKey.MatchString(f.Artifact) && strings.HasPrefix(f.Import, "imp_") && strings.HasPrefix(f.Artifact, "art_")
	fixed := f.Import == "" && f.Artifact == "vfa1_"+f.Ref.VersionID
	if !f.Ref.Valid() || !filmSHA.MatchString(f.Hash) || !filmKey.MatchString(f.Image) || (!legacy && !fixed) {
		return nil, ErrInvalid
	}
	if s.Check == nil || !s.Check.Compatible || !validText(s.Check.State) || hasAny(s.Check.State, "首帧冲突", "首图冲突", "不相容", "起势不符", "无法起步", "未过审") {
		return nil, ErrNotReady
	}
	prompt, err := naturePrompt(s)
	if err != nil {
		return nil, err
	}
	return map[string]any{"project_id": project, "idempotency_key": "film-" + draft, "route": "h3-singularity", "quality_profile": "du-0", "mode": "reference_to_video", "model": "minimax-h3-ref2va", "aspect_ratio": "16:9", "image_guidance": "first_frame", "duration_seconds": s.seconds(), "prompt": "<Picture 1> " + prompt, "references": map[string]any{"images": []any{map[string]string{"artifact_id": f.Artifact, "purpose": "first frame"}}}}, nil
}
func makeFilm(p Principal, key string, r filmApply, prior *filmState) (filmState, error) {
	if !r.validPayload() || !validText(r.Reason) || !ValidID(r.Operation) || !ValidID(r.Expected) || !ValidID(r.Project) {
		return filmState{}, ErrInvalid
	}
	switch r.Action {
	case "sequence":
		if prior != nil {
			return filmState{}, ErrConflict
		}
		return filmState{Sequence: r.Sequence, Phase: "planned", Version: filmIndex.Version, Reason: r.Reason}, nil
	case "cut":
		return prior.selectCut(p, key, r)
	case "draft":
		if r.Shot == nil || r.Hash != "" {
			return filmState{}, ErrInvalid
		}
		if err := prior.checkNextShot(r); err != nil {
			return filmState{}, err
		}
		request, err := compileNature(r.Project, r.Operation, *r.Shot)
		if err != nil {
			return filmState{}, err
		}
		usage, err := usageFor(key, p, r)
		if err != nil {
			return filmState{}, err
		}
		baseline, err := matchRehearsal(key, p, r, usage)
		if err != nil {
			return filmState{}, err
		}
		shot := *r.Shot
		shot.Decisions = nil
		state := filmState{Draft: r.Operation, Parent: r.Parent, Version: filmIndex.Version, Phase: "preview", Shot: shot, Used: usage, Request: request, Reason: r.Reason}
		if prior != nil && prior.Sequence != nil {
			state.Sequence, state.Takes = prior.Sequence, prior.Takes
		}
		state.Digest, err = previewDigest(state, baseline)
		return state, err
	case "approve":
		if r.Receipt != "" || prior == nil || prior.Phase != "preview" || prior.Digest != r.Hash || r.Shot != nil || r.Parent != "" || prior.Version != filmIndex.Version {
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
	return s.loadProduction(ctx, p, id, false)
}

func (s *Service) loadProduction(ctx context.Context, p Principal, id string, readOnly bool) (filmResult, error) {
	if !ValidID(id) {
		return filmResult{}, ErrInvalid
	}
	o, e := s.Open(ctx, p, id, "")
	if e != nil {
		return filmResult{}, e
	}
	// Open rechecks the head after loading the manifest. Never use the
	// previous revision's files to decide whether the new head is empty.
	if o.RevisionID != o.HeadRevisionID {
		return filmResult{}, ErrConflict
	}
	drama := readOnly && o.Manifest.Category == "ai_short_drama"
	if !drama && o.Manifest.Category != "creative_video" {
		return filmResult{}, ErrUnsupported
	}
	result := filmResult{Project: id, Revision: o.HeadRevisionID}
	var data []byte
	e = s.db.QueryRow(ctx, `SELECT plan->'film' FROM studio.project_commits WHERE organization_id=$1 AND project_id=$2 AND revision_id=$3 AND state='committed' AND plan ? 'film'`, p.OrganizationID, id, o.HeadRevisionID).Scan(&data)
	if errors.Is(e, pgx.ErrNoRows) {
		if !drama && !allowsEmptyProduction(o.Manifest, readOnly) {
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

// A project brief or edit is not a server-issued shooting record. It can
// coexist with a null progress read, but a new shoot must not replace it.
// Orphaned shooting files always need reconciliation, even on reads.
func allowsEmptyProduction(m Manifest, readOnly bool) bool {
	for _, f := range m.Files {
		if strings.HasPrefix(f.Path, "Production/") {
			return false
		}
	}
	return readOnly || len(m.DomainDocuments) == 0
}

// A paper rehearsal never has a bound image, approval, digest or a submission path.
func rehearseFilm(p Principal, key string, op filmApply) (any, error) {
	if op.Shot == nil || op.Receipt != "" || op.Hash != "" || op.Parent != "" || op.Shot.Frame != (filmFrame{}) || op.Shot.Check != nil || !validText(op.Reason) {
		return nil, ErrInvalid
	}
	shot := *op.Shot
	prompt, e := naturePrompt(shot)
	if e != nil {
		return nil, e
	}
	used, e := usageFor(key, p, op)
	if e != nil {
		return nil, e
	}
	shot.Decisions = nil
	baseline, e := filmBaseline(p, op.Project, op.Expected, filmIndex.Version, shot, used)
	if e != nil {
		return nil, e
	}
	return map[string]any{"phase": "rehearsal", "rehearsal_receipt": filmReceipt(key, p, op, baseline), "shot": shot, "used": used, "skill_version": filmIndex.Version, "prompt_preview": prompt, "planned_frames": shot.seconds() * 24}, nil
}

func filmOperation(s *Service, ctx context.Context, p Principal, op filmApply, key string) (any, error) {
	if !op.validPayload() || !ValidID(op.Operation) || !ValidID(op.Expected) || !ValidID(op.Project) {
		return nil, ErrInvalid
	}
	if e := writable(ctx, s.db, p, op.Project); e != nil {
		return nil, e
	}
	if op.Action == "rehearse" {
		current, err := s.Open(ctx, p, op.Project, "")
		if err != nil {
			return nil, err
		}
		if current.HeadRevisionID != op.Expected {
			return nil, ErrConflict
		}
		if current.Manifest.Category != "creative_video" {
			return nil, ErrUnsupported
		}
		return rehearseFilm(p, key, op)
	}
	if replay, e := s.filmReplay(ctx, p, op.Project, op.Operation, op); replay != nil || e != nil {
		return replay, e
	}
	if op.Action == "cut" && op.DramaClips != nil {
		return s.cutDrama(ctx, p, key, op)
	}
	cur, e := s.currentFilm(ctx, p, op.Project)
	if e != nil {
		return nil, e
	}
	if cur.Revision != op.Expected {
		return nil, ErrConflict
	}
	// Resolve only after replay. Preserve the submitted operation for its commit
	// digest and put the verified coordinates only in the internal snapshot.
	bound := op
	if op.Action == "draft" && op.Shot != nil && strings.HasPrefix(op.Shot.Frame.Artifact, "vfa1_") {
		shot := *op.Shot
		f := &shot.Frame
		if f.Ref != (ContentRef{}) || f.Import != "" || !ValidID(strings.TrimPrefix(f.Artifact, "vfa1_")) {
			return nil, ErrInvalid
		}
		resolver, ok := s.content.(interface {
			ResolveDeliveryMedia(context.Context, Principal, string, string) (ContentVersion, error)
		})
		if !ok {
			return nil, ErrDependency
		}
		v, err := resolver.ResolveDeliveryMedia(ctx, p, op.Project, f.Artifact)
		if err != nil {
			return nil, err
		}
		if !v.ContentRef.Valid() || "vfa1_"+v.VersionID != f.Artifact || v.OrganizationID != p.OrganizationID || v.SHA256 != f.Hash {
			return nil, ErrForbidden
		}
		f.Ref = v.ContentRef
		bound.Shot = &shot
	}
	st, e := makeFilm(p, key, bound, cur.State)
	if e != nil {
		return nil, e
	}
	if op.Action == "approve" {
		if e = s.verifyFilmDraft(ctx, p, op.Project, cur.Revision, *cur.State); e != nil {
			return nil, e
		}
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

func publicFilmArtifact(item map[string]any, field string) string {
	ref, _ := item[field].(map[string]any)
	store, _ := ref["store_id"].(string)
	artifact, _ := ref["artifact_id"].(string)
	version, _ := ref["version_id"].(string)
	delete(item, field)
	delete(item, "artifact_id")
	if !(ContentRef{StoreID: store, ArtifactID: artifact, VersionID: version}).Valid() {
		return ""
	}
	id := "vfa1_" + version
	item["artifact_id"] = id
	return id
}

// The authenticated production_resolve endpoint retains the approved snapshot.
func publicFilmResponse(data json.RawMessage) json.RawMessage {
	var body map[string]any
	if json.Unmarshal(data, &body) != nil {
		return data
	}
	state, _ := body["production"].(map[string]any)
	if state == nil {
		return data
	}
	shot, _ := state["shot"].(map[string]any)
	frame, _ := shot["frame"].(map[string]any)
	delete(frame, "import_id")
	first := publicFilmArtifact(frame, "content_ref")
	request, _ := state["request"].(map[string]any)
	delete(request, "references")
	if request != nil && first != "" {
		request["references"] = map[string]any{"images": []any{map[string]any{"artifact_id": first, "purpose": "first frame"}}}
	}
	publicFilmArtifact(state, "media")
	takes, _ := state["takes"].([]any)
	for _, item := range takes {
		take, _ := item.(map[string]any)
		publicFilmArtifact(take, "content_ref")
	}
	cut, _ := state["cut"].(map[string]any)
	publicFilmArtifact(cut, "content_ref")
	out, _ := json.Marshal(body)
	return out
}
