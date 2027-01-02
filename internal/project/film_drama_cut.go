package project

import (
	"context"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// The client supplies an existing storyboard location and a fixed media handle.
// Neither raw storage coordinates nor a new shooting request are accepted.
type dramaClip struct {
	Episode  string `json:"episode_key"`
	Scene    string `json:"scene_key"`
	Shot     string `json:"shot_key"`
	Artifact string `json:"artifact_id"`
	In       int    `json:"source_in_frame"`
	Out      int    `json:"source_out_frame"`
}

func (s *Service) cutDrama(ctx context.Context, p Principal, key string, op filmApply) (any, error) {
	opened, err := s.Open(ctx, p, op.Project, "")
	if err != nil {
		return nil, err
	}
	if opened.Manifest.Category != "ai_short_drama" {
		return nil, ErrUnsupported
	}
	if opened.HeadRevisionID != op.Expected {
		return nil, ErrConflict
	}
	clips := make([]filmClip, len(op.DramaClips))
	ids := map[string]bool{}
	shots := map[[3]string]bool{}
	for i, c := range op.DramaClips {
		id, ok := strings.CutPrefix(c.Artifact, "vfa1_")
		loc := [3]string{c.Episode, c.Scene, c.Shot}
		if !ok || !ValidID(id) || ids[id] || shots[loc] || !filmKey.MatchString(c.Episode) || !filmKey.MatchString(c.Scene) || !filmKey.MatchString(c.Shot) {
			return nil, ErrInvalid
		}
		shots[loc], ids[id] = true, true
		clips[i] = filmClip{Take: newID(), In: c.In, Out: c.Out}
	}
	cut, err := decideCut(p, key, op, clips, false)
	if err != nil {
		return nil, err
	}
	resolver, ok := s.content.(interface {
		ResolveDeliveryMedia(context.Context, Principal, string, string) (ContentVersion, error)
	})
	if !ok {
		return nil, ErrDependency
	}
	st := filmState{Version: filmIndex.Version, Phase: "cut", Cut: cut, Reason: op.Reason}
	for i, c := range op.DramaClips {
		v, err := resolver.ResolveDeliveryMedia(ctx, p, op.Project, c.Artifact)
		if err != nil {
			return nil, err
		}
		if !v.ContentRef.Valid() || "vfa1_"+v.VersionID != c.Artifact || v.OrganizationID != p.OrganizationID || v.Source.ProjectID != op.Project ||
			v.Source.Kind != "task_output" || v.Source.ServiceID != "video" || !filmKey.MatchString(v.Source.RunID) || v.MIME != "video/mp4" {
			return nil, ErrForbidden
		}
		if v.Size <= 0 || v.Size > filmMediaLimit {
			return nil, ErrTooLarge
		}
		st.Takes = append(st.Takes, filmTake{Shot: c.Shot, Key: clips[i].Take, Task: v.Source.RunID, Ref: v.ContentRef})
	}
	return s.saveFilm(ctx, p, op.Project, op.Expected, op.Operation, op, st)
}

// bindRanges holds the project decision lock. Only a current, reviewed
// shooting decision for the exact shot may supply a single take.
func (s *Service) bindSingleTakes(ctx context.Context, tx pgx.Tx, p Principal, m Manifest, head string, doc contentObject, cut *filmCut, takes []filmTake) error {
	positions := map[[3]string]int{}
	var keys []string
	for i, c := range cut.DramaClips {
		if _, combined := cut.ranges[i]; !combined {
			positions[[3]string{c.Episode, c.Scene, c.Shot}] = i
			keys = append(keys, c.Shot)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT state FROM studio.project_crew_tasks
 WHERE organization_id=$1 AND project_id=$2 AND state->>'phase'='selected'
 AND state#>>'{assignment,target_kind}'='shot' AND state#>>'{assignment,kind}'='crew'
 AND state#>>'{assignment,stage}'='shooting' AND state#>>'{assignment,target_key}'=ANY($3::text[])
 ORDER BY state#>>'{assignment,input_revision_id}', task_id`, p.OrganizationID, m.ProjectID, keys)
	if err != nil {
		return err
	}
	states, err := pgx.CollectRows(rows, pgx.RowTo[CrewState])
	if err != nil {
		return err
	}
	check := crewInputCheck{after: doc}
	versions := crewFileVersions(m)
	cut.singles = map[int]CrewSelection{}
	for _, st := range states {
		a, sel := st.Assignment, st.Selection
		i, found := positions[[3]string{a.EpisodeKey, a.SceneKey, a.TargetKey}]
		if !found || !a.matchesProductionHead(head, versions) {
			continue
		}
		current, err := check.selectedTake(s, ctx, tx, p, a, head, m)
		if err != nil {
			return err
		}
		if !current {
			continue
		}
		if sel == nil || sel.Event == "" || sel.Event != st.SelectionEvent || sel.Candidate == "" || sel.Candidate != st.Selected || st.Selected != st.Candidate || sel.QC == "" || sel.QC != st.QC {
			return ErrConflict
		}
		idx := slices.IndexFunc(m.Files, func(f File) bool { return f.ID == sel.File.FileID })
		if idx < 0 || m.Files[idx].Content.VersionID != sel.File.VersionID {
			return ErrConflict
		}
		if !strings.HasSuffix(strings.ToLower(m.Files[idx].Path), ".mp4") {
			continue
		}
		if m.Files[idx].Content != takes[i].Ref {
			return ErrConflict
		}
		cut.singles[i] = *sel
	}
	return nil
}

func cutBlocked(owner contentObject) bool {
	state := objectOf(owner["review"])["state"]
	return state == "rejected" || state == "in_review"
}

// A storyboard-only shot may acquire a source for this edit without changing
// the episode's approved selection. A bound video cannot be reassigned.
func dramaSource(owners map[string]contentObject, c dramaClip, m Manifest, ref ContentRef, adopted string) (string, error) {
	path := "episodes/" + c.Episode + "/scenes/" + c.Scene + "/shots/" + c.Shot
	shot := owners[path]
	if shot == nil || cutBlocked(shot) {
		return "", ErrConflict
	}
	sel := str(shot["selected_result_file_id"])
	var file string
	for _, f := range m.Files {
		if f.Content == ref {
			// Registering a selected take as an episode master gives it a
			// delivery path, not a second shooting source.
			if f.Role == "deliverable" && strings.HasPrefix(f.Path, "deliverables/master/") {
				parts := strings.Split(f.Path, "/")
				if sel == "" || f.ID == sel || len(parts) != 4 || !ValidID(parts[2]) {
					return "", ErrConflict
				}
				entry := owners["deliverables/upload_"+strings.ReplaceAll(parts[2], "-", "")]
				if entry["episode_key"] != c.Episode || !hasString(entry["file_ids"], f.ID) {
					return "", ErrConflict
				}
				continue
			}
			if file != "" {
				return "", ErrConflict
			}
			file = f.ID
		}
	}
	if sel != "" && file != sel || adopted != "" && file != adopted {
		return "", ErrConflict
	}
	if len(listOf(shot["result_file_ids"])) > 0 && ((sel == "" && adopted == "") || !hasString(shot["result_file_ids"], file)) {
		return "", ErrConflict
	}
	if file == "" {
		return "", nil
	}
	for name, owner := range owners {
		if !hasString(owner["result_file_ids"], file) {
			continue
		}
		if name != path {
			return "", ErrConflict
		}
		for _, item := range listOf(owner["versions"]) {
			v := objectOf(item)
			if slices.Contains(outputIDs(v, "video"), file) && cutBlocked(v) {
				return "", ErrConflict
			}
		}
	}
	return file, nil
}

func planDramaCut(old Manifest, req CommitRequest, st filmState, doc contentObject, docID string) (preparePlan, error) {
	d := objectOf(doc["ai_short_drama"])
	cut := st.Cut
	if !ValidID(docID) || d == nil || cut == nil || cut.Director == nil || len(cut.DramaClips) < 2 || len(cut.DramaClips) != len(st.Takes) || len(cut.Clips) != len(st.Takes) || uniqueDramaObject(d["deliverables"], cut.ID) != nil {
		return preparePlan{}, ErrConflict
	}
	root := "Production/Edits/" + cut.ID + "/"
	episode := cut.DramaClips[0].Episode
	owners := dramaOwners(d)
	var items []any
	cursor := 0
	for i, c := range cut.DramaClips {
		t := &st.Takes[i]
		binding, combined := cut.ranges[i]
		file := binding.file
		if !combined {
			var err error
			file, err = dramaSource(owners, c, old, t.Ref, cut.singles[i].File.FileID)
			if err != nil {
				return preparePlan{}, err
			}
		}
		if file == "" {
			file = newID()
			old.Files = append(old.Files, File{ID: file, Path: root + "Sources/" + t.Key + ".mp4", Role: "video", Content: t.Ref})
		}
		t.File = file
		run := RunRef{ServiceID: "video", RunID: t.Task}
		if !slices.Contains(old.RunRefs, run) {
			old.RunRefs = append(old.RunRefs, run)
		}
		if c.Episode != episode {
			episode = ""
		}
		item := contentObject{"source": c, "file_id": file, "take_key": t.Key, "task_id": t.Task, "timeline_in_frame": cursor}
		if combined {
			item["shot_keys"] = binding.shots
			item["selection_event_id"] = binding.event
		} else if sel, ok := cut.singles[i]; ok {
			item["selection_event_id"] = sel.Event
		}
		items = append(items, item)
		cursor += c.Out - c.In
	}
	if cursor != cut.Frames {
		return preparePlan{}, ErrInvalid
	}
	// delivery_record_file_ids is reserved for actual customer delivery receipts.
	record := contentObject{
		"key": cut.ID, "title": "基础剪辑 · " + cut.DramaClips[0].Shot + " 起 · 候审片",
		"file_ids": []any{cut.File, cut.Timeline}, "review": contentObject{"state": "unreviewed"},
	}
	if episode != "" {
		record["episode_key"] = episode
	}
	d["deliverables"] = append(listOf(d["deliverables"]), record)
	timeline := contentObject{"edit_id": cut.ID, "basis_revision_id": req.ExpectedRevisionID, "fps": 24, "target_frames": cursor, "items": items, "decision": cut.Decision, "director_review": cut.Director, "reason": st.Reason}
	old.Files = append(old.Files, File{ID: cut.Timeline, Path: root + "timeline.json", Role: "document"}, File{ID: cut.File, Path: "deliverables/edit/" + cut.ID + "/film.mp4", Role: "deliverable"})
	data := filmJSON(doc)
	if err := ValidateDramaContent([]byte(data), old); err != nil {
		return preparePlan{}, err
	}
	return preparePlan{Film: &st, Manifest: old, ManifestWriteID: newID(), Writes: []TextWrite{
		{WriteID: newID(), FileID: cut.Timeline, Text: filmJSON(timeline), MIME: "application/json"},
		{WriteID: newID(), FileID: docID, Text: data, MIME: "application/json"},
	}}, nil
}
