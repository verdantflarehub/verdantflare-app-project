package project

import (
	"context"
	"strings"
	"unicode/utf8"
)

// Match the Dashboard field order used for original-request receipts.
type scoreSourceRequest struct {
	ProjectID          string `json:"project_id"`
	ExpectedRevisionID string `json:"expected_revision_id"`
	CommitID           string `json:"commit_id"`
	Changes            struct {
		Source *scoreSource `json:"set_score_source"`
	} `json:"changes"`
}

type scoreSource struct {
	Key        string `json:"key"`
	ProjectID  string `json:"project_id"`
	RevisionID string `json:"revision_id"`
	SongKey    string `json:"song_key"`
}

func (s *Service) dashboardScoreSource(ctx context.Context, p Principal, r scoreSourceRequest) (Result, error) {
	src := r.Changes.Source
	if src == nil || !ValidID(r.ProjectID) || !ValidID(r.ExpectedRevisionID) || !ValidID(r.CommitID) ||
		!ValidID(src.ProjectID) || !ValidID(src.RevisionID) || src.ProjectID == r.ProjectID ||
		!publicationKey.MatchString(src.Key) || !publicationKey.MatchString(src.SongKey) {
		return Result{}, ErrInvalid
	}
	if err := writable(ctx, s.db, p, r.ProjectID); err != nil {
		return Result{}, err
	}
	doc, err := s.publicationDocument(ctx, p, r.ProjectID, r.ExpectedRevisionID)
	if err != nil {
		return Result{}, err
	}
	cue := uniqueDramaObject(objectOf(doc.Root["ai_short_drama"])["globals"], src.Key)
	if cue == nil || cue["kind"] != "music" {
		return Result{}, ErrInvalid
	}
	if _, err = role(ctx, s.db, p, src.ProjectID); err != nil {
		return Result{}, err
	}
	origin, _, err := revision(ctx, s.db, p.OrganizationID, src.ProjectID, src.RevisionID)
	if err != nil {
		return Result{}, err
	}
	if origin.Category != "music" || origin.ProjectID != src.ProjectID {
		return Result{}, ErrInvalid
	}
	music, err := s.readMusicRevision(ctx, p, origin, src.RevisionID)
	if err != nil {
		return Result{}, err
	}
	// Existing catalogue links always keep their original meaning, including
	// before the workbench existed. Never fall through a duplicate catalogue key.
	registered := 0
	for _, item := range listOf(music["songs"]) {
		if objectOf(item)["key"] == src.SongKey {
			registered++
		}
	}
	if registered > 1 {
		return Result{}, ErrInvalid
	}
	if registered == 0 {
		selected, err := src.workbenchAudio(origin)
		if err != nil {
			return Result{}, err
		}
		if err = s.checkCreativeMusicSource(ctx, p, doc.Opened.Manifest, selected, true); err != nil {
			return Result{}, err
		}
	}
	cue["music_source"] = contentObject{"project_id": src.ProjectID, "revision_id": src.RevisionID, "song_key": src.SongKey}
	return s.commitDramaEdit(ctx, p, doc, r.CommitID, r)
}

// A new song has no project-content catalogue. Match the stable object
// at the pinned revision; never infer a song from the current project head.
func (src scoreSource) workbenchAudio(origin Manifest) (contentObject, error) {
	board, err := readWorkbench(origin)
	if err != nil {
		return nil, err
	}
	objects := []string{"song/" + src.SongKey}
	if src.SongKey == "main" {
		objects = append(objects, "main")
	}
	if ValidID(src.SongKey) {
		objects = append(objects, "draft/"+src.SongKey)
	}
	var match string
	for _, key := range objects {
		if _, exists := board[key]; !exists {
			continue
		}
		if match != "" {
			return nil, ErrInvalid
		}
		match = key
	}
	if match == "" {
		return nil, ErrInvalid
	}
	return selectedSongAudio(origin, src.RevisionID, match)
}

// A cue is a music requirement belonging to this drama, not an approved
// recording. A subsequent music_source binds a fixed song to this cue.
func (edit dramaTextEdit) addScore(d contentObject, commit string) error {
	if d == nil || edit.Kind != "score" || !ValidID(commit) || edit.Key != "score_"+strings.ReplaceAll(commit, "-", "") ||
		edit.Text == "" || strings.TrimSpace(edit.Text) != edit.Text || utf8.RuneCountInString(edit.Text) > 120 ||
		strings.ContainsAny(edit.Text, "\x00\n\r") || !utf8.ValidString(edit.Text) || (edit.Episode == "" && edit.Scene != "") {
		return ErrInvalid
	}
	usageKey := "use_" + edit.Key
	for _, key := range []string{"globals", "usages"} {
		for _, v := range listOf(d[key]) {
			existing := str(objectOf(v)["key"])
			if existing == edit.Key || existing == usageKey {
				return ErrConflict
			}
		}
	}
	if edit.Episode != "" {
		ep := uniqueDramaObject(d["episodes"], edit.Episode)
		if ep == nil {
			return ErrInvalid
		}
		target := contentObject{"episode_key": edit.Episode}
		if edit.Scene != "" {
			if uniqueDramaObject(ep["scenes"], edit.Scene) == nil {
				return ErrInvalid
			}
			target["scene_key"] = edit.Scene
		}
		d["usages"] = append(listOf(d["usages"]), contentObject{"key": usageKey, "global_key": edit.Key, "target": target})
	}
	d["globals"] = append(listOf(d["globals"]), contentObject{"key": edit.Key, "name": edit.Text, "kind": "music", "file_ids": []any{}, "reference_file_ids": []any{}, "definition_refs": []any{}, "input_global_keys": []any{}, "states": []any{}, "versions": []any{}, "selected_versions": []any{}, "generation_record_file_ids": []any{}, "review": contentObject{"state": "unreviewed"}, "definition_review": contentObject{"state": "unreviewed"}})
	return nil
}
