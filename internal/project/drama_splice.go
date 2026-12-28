package project

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// A splice is a human edit to one archived timeline, not a new take selection.
type spliceRequest struct {
	Project  string `json:"project_id"`
	Expected string `json:"expected_revision_id"`
	Commit   string `json:"commit_id"`
	Changes  struct {
		Splice *shotSplice `json:"replace_shot"`
	} `json:"changes"`
}

type shotSplice struct {
	Edit      string `json:"edit_id"`
	Selection string `json:"selection_event_id"`
	Task      string `json:"task_id"`
	Candidate string `json:"candidate_event_id"`
	File      string `json:"file_id"`
	Version   string `json:"version_id"`
	In        int    `json:"in_frame"`
	Out       int    `json:"out_frame"`
}

type splicePlan struct {
	Op                                        shotSplice
	Run                                       string
	Base, Retake                              ContentRef
	Frames                                    int
	Film, Timeline, RetakeDecision, RangeTask string
}

func (sp *splicePlan) selections(ctx context.Context, tx pgx.Tx, p Principal, project string) (CrewState, CrewState, error) {
	var single, group CrewState
	err := tx.QueryRow(ctx, `SELECT a.state,b.state,b.task_id::text FROM studio.project_crew_tasks a
 JOIN studio.project_crew_tasks b USING(organization_id,project_id)
 WHERE a.organization_id=$1 AND a.project_id=$2 AND a.task_id=$3 AND b.state->>'selection_event_id'=$4
 AND b.state#>>'{assignment,target_kind}'='shot_range' AND a.state->>'phase'='selected' AND b.state->>'phase'='selected'
 AND a.state->>'selected_event_id'=$5 AND a.state#>>'{assignment,target_kind}'='shot'
 AND ($6='' OR b.task_id::text=$6)`, p.OrganizationID, project, sp.Op.Task, sp.Op.Selection, sp.Op.Candidate, sp.RangeTask).Scan(&single, &group, &sp.RangeTask)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrConflict
	}
	if err != nil {
		return single, group, err
	}
	a, g := single.Assignment, group.Assignment
	if !g.validRange() || group.Selection == nil || single.Selection == nil || single.QC == "" || single.Selected != single.Candidate ||
		group.Selection.File.VersionID == sp.Op.Version || single.Selection.File.FileID != sp.Op.File || single.Selection.File.VersionID != sp.Op.Version ||
		single.SelectionEvent == "" || sp.RetakeDecision != "" && single.SelectionEvent != sp.RetakeDecision ||
		a.Kind != "crew" || a.Stage != "shooting" || a.EpisodeKey != g.EpisodeKey || a.SceneKey != g.SceneKey || !slices.Contains(g.ShotKeys, a.TargetKey) {
		return single, group, ErrConflict
	}
	sp.RetakeDecision = single.SelectionEvent
	return single, group, nil
}

func (s *Service) dashboardSplice(ctx context.Context, p Principal, r spliceRequest) (Result, error) {
	if !p.Valid() || p.ReviewOrigin != "human_interactive" {
		return Result{}, ErrForbidden
	}
	op := r.Changes.Splice
	if op == nil || op.In < 0 || op.Out <= op.In || op.Out > filmMaxFrames || op.Out-op.In > filmMaxSegment {
		return Result{}, ErrInvalid
	}
	for _, id := range []string{op.Edit, op.Task, op.Selection, op.Candidate, op.File, op.Version} {
		if !ValidID(id) {
			return Result{}, ErrInvalid
		}
	}
	req := CommitRequest{ProjectID: r.Project, ExpectedRevisionID: r.Expected, CommitID: r.Commit, Changes: &Changes{}}
	return s.commitPreparedTx(ctx, p, req, r, false, func(tx pgx.Tx, m Manifest, _ CommitRequest) (preparePlan, error) {
		if m.Category != "ai_short_drama" {
			return preparePlan{}, ErrUnsupported
		}
		parent, err := loadCommit(ctx, tx, p.OrganizationID, r.Project, op.Edit)
		if err != nil {
			return preparePlan{}, err
		}
		sp := &splicePlan{Op: *op, Film: newID(), Timeline: newID()}
		if parent.State != "committed" || len(parent.Plan.Writes) != 2 {
			return preparePlan{}, ErrConflict
		}
		var base, timeline string
		if prev := parent.Plan.Splice; prev != nil {
			base, timeline = prev.Film, prev.Timeline
		} else if f := parent.Plan.Film; f != nil && f.Cut != nil && len(f.Cut.DramaClips) > 0 {
			base, timeline = f.Cut.File, f.Cut.Timeline
		} else {
			return preparePlan{}, ErrConflict
		}
		files := map[string]File{}
		for _, f := range m.Files {
			files[f.ID] = f
		}
		for _, f := range parent.Plan.Manifest.Files {
			if (f.ID == base || f.ID == timeline) && files[f.ID] != f {
				return preparePlan{}, ErrConflict
			}
		}
		sp.Base, sp.Retake = files[base].Content, files[op.File].Content
		if !sp.Base.Valid() || !sp.Retake.Valid() || sp.Retake.VersionID != op.Version || !strings.HasSuffix(strings.ToLower(files[op.File].Path), ".mp4") || parent.Plan.Writes[0].FileID != timeline {
			return preparePlan{}, ErrConflict
		}
		doc, ok, err := s.readProjectContentDoc(ctx, p, m, r.Expected)
		if err != nil {
			return preparePlan{}, err
		}
		d := objectOf(doc["ai_short_drama"])
		old := uniqueDramaObject(d["deliverables"], op.Edit)
		if !ok || !slices.Equal(listOf(old["file_ids"]), []any{base, timeline}) || uniqueDramaObject(d["deliverables"], r.Commit) != nil {
			return preparePlan{}, ErrConflict
		}
		single, group, err := sp.selections(ctx, tx, p, r.Project)
		if err != nil {
			return preparePlan{}, err
		}
		a, g := single.Assignment, group.Assignment
		// Require a registered Video output for this specific single-shot job.
		err = tx.QueryRow(ctx, `SELECT payload#>>'{submission,run_id}' FROM studio.project_crew_events
  WHERE organization_id=$1 AND project_id=$2 AND task_id=$3 AND event_id=$4 AND generation=$5
  AND payload#>>'{submission,service_id}'='video' AND COALESCE(payload#>>'{submission,run_id}','')<>''`, p.OrganizationID, r.Project, op.Task, op.Candidate, single.Generation).Scan(&sp.Run)
		if errors.Is(err, pgx.ErrNoRows) {
			return preparePlan{}, ErrConflict
		}
		if err != nil {
			return preparePlan{}, err
		}
		check := crewInputCheck{after: doc}
		current, err := check.selectedTake(s, ctx, tx, p, a, r.Expected, m)
		if err != nil {
			return preparePlan{}, err
		}
		versions := crewFileVersions(m)
		if !current || !a.matchesProductionHead(r.Expected, versions) || !g.rangeOrder(doc) || !versions.contains([]CrewFile{group.Selection.File}) {
			return preparePlan{}, ErrConflict
		}
		var line contentObject
		if json.Unmarshal([]byte(parent.Plan.Writes[0].Text), &line) != nil || line["edit_id"] != op.Edit || line["fps"] != float64(24) {
			return preparePlan{}, ErrConflict
		}
		count, valid := line["target_frames"].(float64)
		if !valid || count < 1 || count > filmMaxFrames || count != float64(int(count)) {
			return preparePlan{}, ErrConflict
		}
		sp.Frames = int(count)
		found := false
		for _, raw := range listOf(line["items"]) {
			item := objectOf(raw)
			if item["selection_event_id"] != op.Selection {
				continue
			}
			src := objectOf(item["source"])
			at, x := item["timeline_in_frame"].(float64)
			in, y := src["source_in_frame"].(float64)
			out, z := src["source_out_frame"].(float64)
			if !x || !y || !z || at < 0 || in < 0 || out <= in || at+out-in > count {
				return preparePlan{}, ErrConflict
			}
			from, to := int(at), int(at+out-in)
			keys := listOf(item["shot_keys"])
			if found || len(keys) != len(g.ShotKeys) || src["episode_key"] != g.EpisodeKey || src["scene_key"] != g.SceneKey || item["file_id"] != group.Selection.File.FileID || src["artifact_id"] != "vfa1_"+group.Selection.File.VersionID {
				return preparePlan{}, ErrConflict
			}
			for i, k := range g.ShotKeys {
				if keys[i] != k {
					return preparePlan{}, ErrConflict
				}
			}
			if op.In < from || op.Out > to || op.In == from && op.Out == to {
				return preparePlan{}, ErrInvalid
			}
			found = true
		}
		if !found {
			return preparePlan{}, ErrConflict
		}

		line["edit_id"], line["basis_revision_id"], line["replace_shot"], line["shot_key"] = r.Commit, r.Expected, *op, a.TargetKey
		delete(line, "director_review")
		delete(line, "decision")
		delete(line, "reason")
		record := contentObject{"key": r.Commit, "title": a.TargetKey + " 单镜替换 · 候审片", "file_ids": []any{sp.Film, sp.Timeline}, "review": contentObject{"state": "unreviewed"}}
		if episode := str(old["episode_key"]); episode != "" {
			record["episode_key"] = episode
		}
		d["deliverables"] = append(listOf(d["deliverables"]), record)
		m.Files = append(m.Files, File{ID: sp.Film, Role: "deliverable", Path: "deliverables/edit/" + r.Commit + "/film.mp4"}, File{ID: sp.Timeline, Role: "document", Path: "Production/Edits/" + r.Commit + "/timeline.json"})
		var docID string
		for _, entry := range m.DomainDocuments {
			if entry.Type == "project-content" {
				docID = entry.FileID
			}
		}
		body := filmJSON(doc)
		if err := ValidateDramaContent([]byte(body), m); err != nil {
			return preparePlan{}, err
		}
		return preparePlan{Splice: sp, Manifest: m, ManifestWriteID: newID(), Writes: []TextWrite{
			{WriteID: newID(), FileID: sp.Timeline, MIME: "application/json", Text: filmJSON(line)},
			{WriteID: newID(), FileID: docID, MIME: "application/json", Text: body},
		}}, nil
	})
}

func (s *Service) executeSplice(ctx context.Context, p Principal, c *commitRecord) error {
	sp := c.Plan.Splice
	for _, f := range c.Plan.Manifest.Files {
		if f.ID == sp.Film && f.Content.Valid() {
			return nil
		}
	}
	writer, ok := s.content.(binaryArtifact)
	if !ok {
		return ErrDependency
	}
	var clips []filmClip
	if sp.Op.In > 0 {
		clips = append(clips, filmClip{"parent", 0, sp.Op.In})
	}
	clips = append(clips, filmClip{"retake", 0, sp.Op.Out - sp.Op.In})
	if sp.Op.Out < sp.Frames {
		clips = append(clips, filmClip{"parent", sp.Op.Out, sp.Frames})
	}
	access := Access{ProjectID: c.ProjectID, RevisionID: c.Expected}
	load := func(clip filmClip) ([]byte, error) {
		ref := sp.Base
		if clip.Take == "retake" {
			ref = sp.Retake
		}
		v, err := s.content.Metadata(ctx, p, ref, access)
		if err != nil {
			return nil, err
		}
		if v.ContentRef != ref || v.OrganizationID != p.OrganizationID || v.Source.ProjectID != c.ProjectID || v.MIME != "video/mp4" ||
			clip.Take == "parent" && v.Source.Kind != "user_edit" || clip.Take == "retake" && (v.Source.Kind != "task_output" || v.Source.ServiceID != "video" || v.Source.RunID != sp.Run) {
			return nil, ErrForbidden
		}
		if v.Size <= 0 || v.Size > filmMediaLimit {
			return nil, ErrTooLarge
		}
		data, err := s.content.Read(ctx, p, ref, access, filmMediaLimit)
		if err != nil {
			return nil, err
		}
		if int64(len(data)) != v.Size || !checkedHash(data, v.SHA256) {
			return nil, ErrDependency
		}
		return data, nil
	}
	data, _, err := renderSegments(ctx, clips, sp.Frames, true, load)
	if err != nil {
		return err
	}
	v, err := writer.WriteBytes(ctx, p, c.ProjectID, BinaryWrite{WriteID: sp.Film, FileID: sp.Film, Data: data, MIME: "video/mp4"})
	if err != nil {
		return err
	}
	if !v.ContentRef.Valid() || v.OrganizationID != p.OrganizationID || v.Source.ProjectID != c.ProjectID || v.Source.Kind != "user_edit" || v.MIME != "video/mp4" || !checkedHash(data, v.SHA256) {
		return ErrDependency
	}
	for i, f := range c.Plan.Manifest.Files {
		if f.ID == sp.Film {
			c.Plan.Manifest.Files[i].Content = v.ContentRef
		}
	}
	return s.savePlan(ctx, p, *c)
}
