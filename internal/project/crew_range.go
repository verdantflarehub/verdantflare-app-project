package project

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

func (a CrewAssignment) shotJob() bool {
	return a.TargetKind == "shot" || a.TargetKind == "shot_range"
}

func (a CrewAssignment) validRange() bool {
	if a.Kind != "crew" || a.Stage != "shooting" || !a.Human || len(a.Inputs) == 0 || !filmKey.MatchString(a.EpisodeKey) || !filmKey.MatchString(a.SceneKey) || len(a.ShotKeys) < 2 || a.TargetKey != a.ShotKeys[0] {
		return false
	}
	seen := map[string]bool{}
	for _, k := range a.ShotKeys {
		if seen[k] || !filmKey.MatchString(k) {
			return false
		}
		seen[k] = true
	}
	return true
}

func (a CrewAssignment) rangeOrder(root contentObject) bool {
	ep := uniqueDramaObject(objectOf(root["ai_short_drama"])["episodes"], a.EpisodeKey)
	scene := uniqueDramaObject(ep["scenes"], a.SceneKey)
	positions := map[string]int{}
	for i, v := range listOf(scene["shots"]) {
		row := objectOf(v)
		key := str(row["key"])
		if _, dup := positions[key]; dup {
			return false
		}
		positions[key] = i
	}
	shots := listOf(scene["shots"])
	for i, k := range a.ShotKeys {
		j, found := positions[k]
		if !found || j != positions[a.TargetKey]+i {
			return false
		}
		seconds, _ := objectOf(shots[j])["duration_seconds"].(float64)
		if seconds <= 0 {
			return false
		}
	}
	return true
}

func (check *crewInputCheck) rangeCurrent(s *Service, ctx context.Context, q queryer, p Principal, a CrewAssignment, head string, m Manifest, selectedTake bool) (bool, error) {
	if !a.validRange() || m.Category != "ai_short_drama" {
		return false, nil
	}
	object := strings.Join([]string{"range", a.EpisodeKey, a.SceneKey, a.TargetKey, a.ShotKeys[len(a.ShotKeys)-1]}, "/")
	w, err := readWorkbench(m)
	if err != nil {
		return false, err
	}
	order, note := w[object]["order"], w[object]["requirement"]
	var keys []string
	if !order.Human || !note.Human || strings.TrimSpace(note.Value) == "" || json.Unmarshal([]byte(order.Value), &keys) != nil || !slices.Equal(keys, a.ShotKeys) {
		return false, nil
	}
	if check.after == nil {
		root, ok, e := s.readProjectContentDoc(ctx, p, m, head)
		if e != nil || !ok {
			return false, e
		}
		check.after = root
	}
	if !a.rangeOrder(check.after) {
		return false, nil
	}
	if a.Revision == head {
		return true, nil
	}
	one := a
	one.TargetKind, one.ShotKeys = "shot", nil
	for _, k := range a.ShotKeys {
		one.TargetKey = k
		if ok, e := check.matches(s, ctx, q, p, one, head, m, selectedTake); !ok || e != nil {
			return false, e
		}
	}
	old, e := readWorkbench(check.manifest)
	if e != nil {
		return false, e
	}
	for _, field := range []string{"order", "requirement"} {
		x, y := old[object][field], w[object][field]
		if x.Version != y.Version || x.workValue != y.workValue || x.Human != y.Human {
			return false, nil
		}
	}
	return true, nil
}

// Under the project decision lock only an explicitly named, identical
// range may be superseded. A failed new selection rolls back both changes.
func replaceCrewRange(ctx context.Context, tx pgx.Tx, p Principal, r CrewRequest, a CrewAssignment, hash string) error {
	rows, err := tx.Query(ctx, `SELECT task_id::text,state FROM studio.project_crew_tasks
 WHERE organization_id=$1 AND project_id=$2 AND task_id<>$3 AND state->>'phase'='selected'
 AND state#>>'{assignment,target_kind}'='shot_range'
 AND state#>>'{assignment,episode_key}'=$4 AND state#>>'{assignment,scene_key}'=$5
 AND (state#>'{assignment,shot_keys}') ?| $6::text[]`, p.OrganizationID, r.ProjectID, r.TaskID, a.EpisodeKey, a.SceneKey, a.ShotKeys)
	if err != nil {
		return err
	}
	defer rows.Close()
	var task string
	var prior CrewState
	for rows.Next() {
		if task != "" {
			return ErrConflict
		}
		if err := rows.Scan(&task, &prior); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if task == "" && r.Submission.Previous == "" {
		return nil
	}
	if task == "" || prior.SelectionEvent == "" || r.Submission.Previous != prior.SelectionEvent || !slices.Equal(a.ShotKeys, prior.Assignment.ShotKeys) {
		return ErrConflict
	}
	prior.Selected, prior.SelectionEvent, prior.Selection, prior.Phase = "", "", nil, "waiting_human"
	if _, err = tx.Exec(ctx, `UPDATE studio.project_crew_tasks SET state=$4 WHERE organization_id=$1 AND project_id=$2 AND task_id=$3`, p.OrganizationID, r.ProjectID, task, prior); err != nil {
		return err
	}
	receipt := crewReceipt{Event: r.Event, Generation: prior.Generation, Phase: prior.Phase}
	_, err = tx.Exec(ctx, `INSERT INTO studio.project_crew_events(organization_id,project_id,task_id,event_id,generation,actor,action,request_hash,payload,receipt)
 VALUES($1,$2,$3,$4,$5,$6,'superseded',$7,$8,$9)`, p.OrganizationID, r.ProjectID, task, r.Event, prior.Generation, p.SubjectID, hash, r, receipt)
	return err
}

func (a CrewAssignment) videoDelivery(x *CrewSubmission) bool {
	return a.Kind == "crew" && a.Stage == "shooting" && a.shotJob() && (x.Service == "video" || x.Service == "video-mcp")
}

func (s *Service) checkCrewVideo(ctx context.Context, tx pgx.Tx, p Principal, r CrewRequest, a CrewAssignment, m Manifest, head string, x *CrewSubmission) error {
	if x.File == nil || x.Run == "" {
		return ErrConflict
	}
	for _, input := range a.Inputs {
		if input.FileID == x.File.FileID {
			return ErrConflict
		}
	}
	source, _, err := revision(ctx, tx, p.OrganizationID, m.ProjectID, a.Revision)
	if err != nil {
		return err
	}
	for _, f := range source.Files {
		if f.Content.VersionID == x.File.VersionID {
			return ErrConflict
		}
	}
	for _, f := range m.Files {
		if f.ID != x.File.FileID || f.Content.VersionID != x.File.VersionID {
			continue
		}
		v, err := s.content.Metadata(ctx, p, f.Content, Access{ProjectID: m.ProjectID, RevisionID: head})
		if err != nil {
			return err
		}
		if !strings.HasSuffix(strings.ToLower(f.Path), ".mp4") || !v.ContentRef.Valid() || v.ContentRef != f.Content ||
			v.OrganizationID != p.OrganizationID || v.Source.ProjectID != m.ProjectID || v.MIME != "video/mp4" || v.Size <= 0 ||
			v.Source.Kind != "task_output" || v.Source.ServiceID != x.Service || v.Source.RunID != x.Run {
			return ErrConflict
		}
		dispatch, err := originalTakeDispatch(ctx, tx, p.OrganizationID, m.ProjectID, v)
		if err != nil {
			return err
		}
		if dispatch.Task != r.TaskID || dispatch.Generation != r.Generation {
			return ErrConflict
		}
		return nil
	}
	return ErrConflict
}

type cutRange struct {
	file, event string
	shots       []string
}

// Bind each selected take once, at the first original shot. A range candidate
// has no single-shot fallback, even after restore or reassignment.
func (c *filmCut) bindRanges(ctx context.Context, tx pgx.Tx, org string, m Manifest, doc contentObject, takes []filmTake) error {
	if len(takes) != len(c.DramaClips) {
		return ErrInvalid
	}
	if err := advisory(ctx, tx, "crew-range:"+org+":"+m.ProjectID); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT state FROM studio.project_crew_tasks
 WHERE organization_id=$1 AND project_id=$2 AND state->>'phase'='selected'
 AND state#>>'{assignment,target_kind}'='shot_range'`, org, m.ProjectID)
	if err != nil {
		return err
	}
	defer rows.Close()
	c.ranges = map[int]cutRange{}
	for rows.Next() {
		var st CrewState
		if err := rows.Scan(&st); err != nil {
			return err
		}
		a := st.Assignment
		for i, clip := range c.DramaClips {
			if a.EpisodeKey != clip.Episode || a.SceneKey != clip.Scene || !slices.Contains(a.ShotKeys, clip.Shot) {
				continue
			}
			if _, dup := c.ranges[i]; dup || clip.Shot != a.TargetKey || !a.validRange() || !a.rangeOrder(doc) || st.Selection == nil || st.SelectionEvent == "" {
				return ErrConflict
			}
			file := st.Selection.File
			if takes[i].Ref.VersionID != file.VersionID || !slices.ContainsFunc(m.Files, func(f File) bool { return f.ID == file.FileID && f.Content == takes[i].Ref }) {
				return ErrConflict
			}
			c.ranges[i] = cutRange{file.FileID, st.SelectionEvent, a.ShotKeys}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	var singles []string
	for i, t := range takes {
		if _, combined := c.ranges[i]; !combined {
			singles = append(singles, t.Ref.VersionID)
		}
	}
	if len(singles) == 0 {
		return nil
	}
	var reserved bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM studio.project_crew_events e
 JOIN studio.project_crew_events d USING(organization_id,project_id,task_id,generation)
 WHERE e.organization_id=$1 AND e.project_id=$2 AND e.action='submit'
 AND e.payload#>>'{submission,kind}'='candidate'
 AND e.payload#>>'{submission,file,version_id}'=ANY($3::text[])
 AND d.action IN ('dispatch','reassign') AND d.payload#>>'{assignment,target_kind}'='shot_range')`, org, m.ProjectID, singles).Scan(&reserved)
	if err != nil {
		return err
	}
	if reserved {
		return ErrConflict
	}
	return nil
}
