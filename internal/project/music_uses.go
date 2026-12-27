package project

import (
	"context"
	"slices"
)

// MusicUse identifies a location in the consumer's head, but RevisionID
// always refers to the immutable music project revision, never the consumer.
type MusicUse struct {
	Kind       string      `json:"kind"`
	RevisionID string      `json:"revision_id"`
	Key        string      `json:"key,omitempty"`
	Name       string      `json:"name,omitempty"`
	SongKey    string      `json:"song_key,omitempty"`
	Episodes   []string    `json:"episodes,omitempty"`
	FileID     string      `json:"file_id,omitempty"`
	Content    *ContentRef `json:"content_ref,omitempty"`
	Variant    string      `json:"variant_key,omitempty"`
	State      string      `json:"state,omitempty"`
	Number     int         `json:"number,omitempty"`
}

func scoreUses(drama contentObject, musicID string) []MusicUse {
	out := []MusicUse{}
	titles := map[string]string{}
	for _, ep := range listOf(drama["episodes"]) {
		row := objectOf(ep)
		titles[str(row["key"])] = str(row["title"])
	}
	byKey := map[string]int{}
	for _, v := range listOf(drama["globals"]) {
		cue := objectOf(v)
		src := objectOf(cue["music_source"])
		if cue["kind"] != "music" || src["project_id"] != musicID || !ValidID(str(src["revision_id"])) {
			continue
		}
		key := str(cue["key"])
		byKey[key] = len(out)
		out = append(out, MusicUse{Kind: "score", Key: key, Name: str(cue["name"]), RevisionID: str(src["revision_id"]), SongKey: str(src["song_key"])})
	}
	for _, v := range listOf(drama["usages"]) {
		use := objectOf(v)
		i, ok := byKey[str(use["global_key"])]
		if !ok {
			continue
		}
		title := titles[str(objectOf(use["target"])["episode_key"])]
		if title != "" && !slices.Contains(out[i].Episodes, title) {
			out[i].Episodes = append(out[i].Episodes, title)
		}
	}
	return out
}

func videoMusicUses(work contentObject, musicID string, handoff *SourceWork) []MusicUse {
	out := []MusicUse{}
	audio := func(row contentObject) (MusicUse, bool) {
		src := objectOf(row["music_source"])
		ref := exportRef(src["content_ref"])
		if src["kind"] != "project_file" || src["project_id"] != musicID || !ValidID(str(src["revision_id"])) || !ValidID(str(src["file_id"])) || !ref.Valid() {
			return MusicUse{}, false
		}
		return MusicUse{RevisionID: str(src["revision_id"]), FileID: str(src["file_id"]), Content: &ref}, true
	}
	// An MV normally has the same music in the handoff and its brief.
	if u, ok := audio(work); ok && (handoff == nil || handoff.ProjectID != musicID || handoff.RevisionID != u.RevisionID) {
		u.Kind = "brief"
		out = append(out, u)
	}
	edits := map[string]MusicUse{}
	for i, v := range listOf(work["edits"]) {
		edit := objectOf(v)
		if u, ok := audio(edit); ok {
			u.Kind = "edit"
			u.Key = str(edit["key"])
			u.Number = i + 1
			edits[u.Key] = u
			out = append(out, u)
		}
	}
	numbers := map[string]int{}
	for _, v := range listOf(work["packages"]) {
		pack := objectOf(v)
		variant := str(pack["variant_key"])
		numbers[variant]++
		if u, ok := edits[str(pack["edit_key"])]; ok {
			u.Kind = "package"
			u.Key = str(pack["key"])
			u.Variant = variant
			u.State = str(pack["state"])
			u.Number = numbers[variant]
			out = append(out, u)
		}
	}
	return out
}

// Enrich one already-authorized page only. A missing projection means
// unknown, while [] means this revision has no matching document references.
func (s *Service) listMusicUses(ctx context.Context, p Principal, id string, items []ListItem) error {
	if _, err := role(ctx, s.db, p, id); err != nil {
		return err
	}
	var music bool
	if err := s.db.QueryRow(ctx, "SELECT category='music' FROM studio.projects WHERE organization_id=$1 AND project_id=$2", p.OrganizationID, id).Scan(&music); err != nil {
		return err
	}
	if !music {
		return ErrInvalid
	}
	for i := range items {
		row := &items[i]
		m, _, err := revision(ctx, s.db, p.OrganizationID, row.ProjectID, row.HeadRevisionID)
		if err != nil {
			return err
		}
		uses := []MusicUse{}
		if slices.ContainsFunc(m.DomainDocuments, func(d DomainDocument) bool { return d.Type == "project-content" }) {
			root, ok, e := s.readProjectContentDoc(ctx, p, m, row.HeadRevisionID)
			if e != nil || !ok || root["category"] != row.Category {
				continue
			}
			if row.Category == "ai_short_drama" {
				uses = scoreUses(objectOf(root[row.Category]), id)
			} else {
				uses = videoMusicUses(objectOf(root[row.Category]), id, row.SourceWork)
			}
		}
		row.MusicUses = &uses
	}
	// Recheck access after potentially slow document reads. A cached document
	// cannot grant continued access to either side of a relationship.
	for _, row := range items {
		if _, err := role(ctx, s.db, p, row.ProjectID); err != nil {
			return err
		}
	}
	_, err := role(ctx, s.db, p, id)
	return err
}
