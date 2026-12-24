package project

import (
	"context"
	"encoding/json"
	"fmt"
)

type filmClip struct {
	Take string `json:"take_key"`
	In   int    `json:"source_in_frame"`
	Out  int    `json:"source_out_frame"`
}

type filmCut struct {
	ID       string      `json:"edit_id"`
	Clips    []filmClip  `json:"clips"`
	Decision filmUsage   `json:"decision"`
	Timeline string      `json:"timeline_file_id"`
	File     string      `json:"file_id"`
	Output   *ContentRef `json:"content_ref,omitempty"`
}

func (st *filmState) selectCut(p Principal, key string, op filmApply) (filmState, error) {
	if st == nil || st.Phase != "archived" || st.Sequence == nil || len(op.Clips) != len(st.Sequence.Shots) {
		return filmState{}, ErrConflict
	}
	d := *op.Edit
	if (d.Role != "crew-editing" && d.Role != "crew-videoedit") || d.Field != "clips" || d.Beat != "" || !validText(d.Reason) {
		return filmState{}, ErrInvalid
	}
	method, ok := referencedMethod(key, p, op, d)
	if !ok {
		return filmState{}, ErrForbidden
	}
	for i, clip := range op.Clips {
		board := st.Sequence.Shots[i]
		if !ValidID(clip.Take) || clip.In < 0 || clip.Out > 24*16 || clip.Out <= clip.In || clip.Out-clip.In != board.Frames {
			return filmState{}, ErrInvalid
		}
		take, ok := st.take(clip.Take)
		if !ok || take.Shot != board.ID {
			return filmState{}, ErrConflict
		}
	}
	use := filmUsage{Role: d.Role, Source: method.Source, Method: method.ID, Title: method.Title, Hash: method.SHA, Position: d.Field, Reason: d.Reason}
	cut := &filmCut{ID: op.Operation, Clips: op.Clips, Decision: use, File: newID(), Timeline: newID()}
	return filmState{Version: filmIndex.Version, Phase: "cut", Sequence: st.Sequence, Takes: st.Takes, Cut: cut, Reason: op.Reason}, nil
}

func (st filmState) take(key string) (filmTake, bool) {
	for _, take := range st.Takes {
		if take.Key == key {
			return take, true
		}
	}
	return filmTake{}, false
}

// Only the server's archive receipts can supply file IDs and content versions.
// Stage the selection, timeline and package together in one prepared commit.
func planFilmCut(old Manifest, req CommitRequest, st filmState, doc contentObject, docID string) (preparePlan, error) {
	creative := objectOf(doc["creative_video"])
	takes, err := indexObjects(creative["takes"], "takes")
	if err != nil || !ValidID(docID) || len(listOf(creative["edits"])) != 0 {
		return preparePlan{}, ErrConflict
	}
	cut := st.Cut
	var items []any
	cursor := 0
	for _, clip := range cut.Clips {
		take, ok := st.take(clip.Take)
		entry := takes[clip.Take]
		if !ok || entry["status"] != "candidate" || entry["file_id"] != take.File || entry["shot_key"] != take.Shot || objectOf(entry["run_ref"])["run_id"] != take.Task {
			return preparePlan{}, ErrConflict
		}
		pinned := false
		for _, file := range old.Files {
			if file.ID == take.File && file.Content == take.Ref && file.Role == "video" {
				pinned = true
				break
			}
		}
		if !pinned {
			return preparePlan{}, ErrConflict
		}
		entry["status"] = "selected"
		ref := contentObject{"basis_revision_id": req.ExpectedRevisionID, "file_id": take.File, "content_ref": take.Ref}
		items = append(items, contentObject{"take_key": clip.Take, "media_ref": ref, "source_in_frame": clip.In, "source_out_frame": clip.Out, "timeline_in_frame": cursor})
		cursor += clip.Out - clip.In
	}
	fps := contentObject{"num": 24, "den": 1}
	edit := contentObject{"key": cut.ID, "parent_key": nil, "project_file_id": cut.Timeline, "fps": fps, "items": items, "state": "rough"}
	creative["edits"] = []any{edit}
	creative["packages"] = []any{contentObject{"key": cut.ID, "variant_key": cut.ID, "edit_key": cut.ID, "media_file_id": cut.File, "state": "candidate", "review_keys": []any{}, "attachment_file_ids": []any{}}}
	path := "Production/Edits/" + cut.ID + "/"
	timeline := contentObject{"edit": edit, "decision": cut.Decision, "reason": st.Reason}
	old.Files = append(old.Files, File{ID: cut.Timeline, Path: path + "timeline.json", Role: "document"}, File{ID: cut.File, Path: path + "film.mp4", Role: "video"})
	return preparePlan{Film: &st, Manifest: old, ManifestWriteID: newID(), Writes: []TextWrite{
		{WriteID: newID(), FileID: cut.Timeline, Text: filmJSON(timeline), MIME: "application/json"},
		{WriteID: newID(), FileID: docID, Text: filmJSON(doc), MIME: "application/json"},
	}}, nil
}

// Complete the candidate only after probing the exported file. Neither source
// nor result bytes enter the commit log or cross the Studio MCP connection.
func finishFilmCut(plan *preparePlan, info filmMediaInfo, output ContentRef) error {
	cut := plan.Film.Cut
	if !output.Valid() || info.Frames != filmCutFrames || len(plan.Writes) != 2 {
		return ErrInvalid
	}
	var doc contentObject
	if err := json.Unmarshal([]byte(plan.Writes[1].Text), &doc); err != nil {
		return ErrInvalid
	}
	audio := "mute"
	if info.Audio {
		audio = "full"
	}
	creative := objectOf(doc["creative_video"])
	creative["delivery_variants"] = []any{contentObject{
		"key": cut.ID, "edit_key": cut.ID, "channel": "studio", "territory": "internal", "language": "und",
		"fps": contentObject{"num": 24, "den": 1}, "target_frames": info.Frames, "width": info.Width, "height": info.Height, "audio_mode": audio,
	}}
	for i, f := range plan.Manifest.Files {
		if f.ID == cut.File {
			plan.Manifest.Files[i].Content = output
		}
	}
	data := filmJSON(doc)
	if _, err := creativeShape([]byte(data), plan.Manifest); err != nil {
		return fmt.Errorf("film cut: %w", err)
	}
	plan.Writes[1].Text = data
	cut.Output = &output
	return nil
}

func (s *Service) executeFilmCut(ctx context.Context, p Principal, c *commitRecord) error {
	st := c.Plan.Film
	if st == nil || st.Cut == nil || st.Cut.Output != nil {
		return nil
	}
	writer, ok := s.content.(binaryArtifact)
	if !ok {
		return ErrDependency
	}
	access := Access{ProjectID: c.ProjectID, RevisionID: c.Expected}
	load := func(clip filmClip) ([]byte, error) {
		take, found := st.take(clip.Take)
		if !found {
			return nil, ErrInvalid
		}
		v, err := s.content.Metadata(ctx, p, take.Ref, access)
		if err != nil {
			return nil, err
		}
		if v.OrganizationID != p.OrganizationID || v.ContentRef != take.Ref || v.Source.ProjectID != c.ProjectID ||
			v.Source.Kind != "task_output" || v.Source.ServiceID != "video" || v.Source.RunID != take.Task || v.MIME != "video/mp4" {
			return nil, ErrForbidden
		}
		if v.Size <= 0 || v.Size > filmMediaLimit {
			return nil, ErrTooLarge
		}
		data, err := s.content.Read(ctx, p, take.Ref, access, filmMediaLimit)
		if err != nil {
			return nil, err
		}
		if int64(len(data)) != v.Size || !checkedHash(data, v.SHA256) {
			return nil, ErrDependency
		}
		return data, nil
	}
	data, info, err := renderFilmCut(ctx, st.Cut.Clips, load)
	if err != nil {
		return err
	}
	file := st.Cut.File
	v, err := writer.WriteBytes(ctx, p, c.ProjectID, BinaryWrite{WriteID: file, FileID: file, Data: data, MIME: "video/mp4"})
	if err != nil {
		return err
	}
	if !v.ContentRef.Valid() || v.OrganizationID != p.OrganizationID || v.Source.ProjectID != c.ProjectID ||
		v.Source.Kind != "user_edit" || v.MIME != "video/mp4" || !checkedHash(data, v.SHA256) {
		return ErrDependency
	}
	if err = finishFilmCut(&c.Plan, info, v.ContentRef); err != nil {
		return err
	}
	return s.savePlan(ctx, p, *c)
}
