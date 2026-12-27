package project

import (
	"context"
	"encoding/json"
	"regexp"
)

// CreativeExport renders an existing immutable timeline. There is no caller-
// supplied URL, file handle, replacement take, approval or director decision.
type CreativeExport struct {
	EditKey string `json:"edit_key"`
	Aspect  string `json:"aspect"`
}
type exportPlan struct {
	CreativeExport
	File     string `json:"file_id"`
	Document string `json:"document_id"`
	Write    string `json:"write_id"`
}

var exportKey = regexp.MustCompile("^[a-zA-Z0-9_-]{1,96}$")

func prepareExport(m Manifest, r CommitRequest) (preparePlan, error) {
	if m.Category != "creative_video" || r.Manifest != nil || len(r.Reselected) > 0 || r.Changes == nil || r.Changes.CreativeExport == nil || *r.Changes != (Changes{CreativeExport: r.Changes.CreativeExport}) {
		return preparePlan{}, ErrInvalid
	}
	x := *r.Changes.CreativeExport
	if !exportKey.MatchString(x.EditKey) {
		return preparePlan{}, ErrInvalid
	}
	switch x.Aspect {
	case "original", "landscape", "portrait", "square":
	default:
		return preparePlan{}, ErrInvalid
	}
	for _, d := range m.DomainDocuments {
		if d.Type == "project-content" {
			return preparePlan{Manifest: m, ManifestWriteID: newID(), Export: &exportPlan{CreativeExport: x, Document: d.FileID, File: newID(), Write: newID()}}, nil
		}
	}
	return preparePlan{}, ErrInvalid
}

type exportTimeline struct {
	rate   frameRate
	clips  []filmClip
	refs   map[string]ContentRef
	frames int
	music  contentObject
}

func exportRef(value any) ContentRef {
	r := objectOf(value)
	return ContentRef{StoreID: str(r["store_id"]), ArtifactID: str(r["artifact_id"]), VersionID: str(r["version_id"])}
}
func exportTimelineFor(m Manifest, work contentObject, key, commit string) (exportTimeline, error) {
	var tl exportTimeline
	for _, name := range []string{"delivery_variants", "packages"} {
		for _, v := range listOf(work[name]) {
			if objectOf(v)["key"] == commit {
				return tl, ErrInvalid
			}
		}
	}
	edits, err := indexObjects(work["edits"], "edits")
	if err != nil {
		return tl, err
	}
	edit := edits[key]
	fps := objectOf(edit["fps"])
	tl.rate = frameRate{int(numeric(fps["num"])), int(numeric(fps["den"]))}
	items := listOf(edit["items"])
	if !tl.rate.valid() || len(items) == 0 || len(items) > filmMaxClips {
		return tl, ErrInvalid
	}
	takes, err := indexObjects(work["takes"], "takes")
	if err != nil {
		return tl, err
	}
	files := map[string]ContentRef{}
	for _, f := range m.Files {
		files[f.ID] = f.Content
	}
	tl.refs = map[string]ContentRef{}
	for _, v := range items {
		i := objectOf(v)
		media := objectOf(i["media_ref"])
		take := str(i["take_key"])
		ref := exportRef(media["content_ref"])
		// A later replacement must never retarget an older edit. Selection
		// was checked on insertion. Recheck the immutable binding, not its rank.
		if !ref.Valid() || files[str(media["file_id"])] != ref || takes[take] == nil || takes[take]["file_id"] != media["file_id"] {
			return tl, ErrInvalid
		}
		clip := filmClip{Take: take, In: int(numeric(i["source_in_frame"])), Out: int(numeric(i["source_out_frame"]))}
		if clip.In < 0 || clip.Out <= clip.In || clip.Out > tl.rate.maxFrames() || numeric(i["timeline_in_frame"]) != float64(tl.frames) {
			return tl, ErrInvalid
		}
		tl.frames += clip.Out - clip.In
		if tl.frames > tl.rate.maxFrames() {
			return tl, ErrTooLarge
		}
		tl.clips = append(tl.clips, clip)
		tl.refs[take] = ref
	}
	tl.music = objectOf(edit["music_source"])
	if tl.music != nil && (tl.music["kind"] != "project_file" || !creativeMusicCleared(work, tl.music, "studio", "internal")) {
		return tl, ErrForbidden
	}
	return tl, nil
}
func (s *Service) exportInput(ctx context.Context, p Principal, scope Access, ref ContentRef, music bool) ([]byte, string, error) {
	v, err := s.content.Metadata(ctx, p, ref, scope)
	if err != nil {
		return nil, "", err
	}
	if v.OrganizationID != p.OrganizationID || v.ContentRef != ref || v.Source.ProjectID != scope.ProjectID {
		return nil, "", ErrForbidden
	}
	format := "mov"
	if music {
		switch v.MIME {
		case "audio/mpeg":
			format = "mp3"
		case "audio/wav", "audio/x-wav":
			format = "wav"
		case "audio/mp4":
		case "audio/flac":
			format = "flac"
		default:
			return nil, "", ErrInvalid
		}
	} else if v.MIME != "video/mp4" {
		return nil, "", ErrInvalid
	}
	if v.Size <= 0 || v.Size > filmMediaLimit {
		return nil, "", ErrTooLarge
	}
	b, err := s.content.Read(ctx, p, ref, scope, filmMediaLimit)
	if err != nil {
		return nil, "", err
	}
	if int64(len(b)) != v.Size || !checkedHash(b, v.SHA256) {
		return nil, "", ErrDependency
	}
	return b, format, nil
}

func (s *Service) executeExport(ctx context.Context, p Principal, c *commitRecord) error {
	x := c.Plan.Export
	if x == nil || len(c.Plan.Writes) != 0 {
		return nil
	}
	writer, ok := s.content.(binaryArtifact)
	if !ok {
		return ErrDependency
	}
	m := c.Plan.Manifest
	root, found, err := s.readProjectContentDoc(ctx, p, m, c.Expected)
	if err != nil {
		return err
	}
	if !found {
		return ErrInvalid
	}
	work := objectOf(root["creative_video"])
	tl, err := exportTimelineFor(m, work, x.EditKey, c.CommitID)
	if err != nil {
		return err
	}
	if tl.music != nil {
		if err = s.checkCreativeMusicSource(ctx, p, m, tl.music, true); err != nil {
			return err
		}
	}
	load := func(ctx context.Context, ref ContentRef, music bool) ([]byte, string, error) {
		scope := Access{ProjectID: c.ProjectID, RevisionID: c.Expected}
		if music {
			scope = Access{ProjectID: str(tl.music["project_id"]), RevisionID: str(tl.music["revision_id"])}
		}
		return s.exportInput(ctx, p, scope, ref, music)
	}
	data, info, err := renderExport(ctx, tl, x.Aspect, load)
	if err != nil {
		return err
	}
	v, err := writer.WriteBytes(ctx, p, c.ProjectID, BinaryWrite{WriteID: x.File, FileID: x.File, Data: data, MIME: "video/mp4"})
	if err != nil {
		return err
	}
	if !v.ContentRef.Valid() || v.OrganizationID != p.OrganizationID || v.Source.ProjectID != c.ProjectID || v.Source.Kind != "user_edit" || v.MIME != "video/mp4" || !checkedHash(data, v.SHA256) {
		return ErrDependency
	}
	if err = finishExport(c, root, info, tl.rate, v.ContentRef); err != nil {
		return err
	}
	return s.savePlan(ctx, p, *c)
}

func finishExport(c *commitRecord, root contentObject, info filmMediaInfo, rate frameRate, ref ContentRef) error {
	plan := &c.Plan
	x := plan.Export
	work := objectOf(root["creative_video"])
	audio := "mute"
	if info.Audio {
		audio = "full"
	}
	variant := contentObject{"key": c.CommitID, "edit_key": x.EditKey, "channel": "studio", "territory": "internal", "language": "und", "target_frames": info.Frames, "width": info.Width, "height": info.Height, "fps": contentObject{"num": rate.num, "den": rate.den}, "audio_mode": audio}
	pack := contentObject{"key": c.CommitID, "variant_key": c.CommitID, "edit_key": x.EditKey, "media_file_id": x.File, "attachment_file_ids": []any{}, "review_keys": []any{}, "state": "candidate"}
	work["delivery_variants"] = append(listOf(work["delivery_variants"]), variant)
	work["packages"] = append(listOf(work["packages"]), pack)
	plan.Manifest.Files = append(plan.Manifest.Files, File{ID: x.File, Content: ref, Path: "Production/Edits/" + c.CommitID + "/" + x.Aspect + ".mp4", Role: "video"})
	b, err := json.Marshal(root)
	if err != nil || len(b) > MaxManifestBytes {
		return ErrTooLarge
	}
	if _, err = creativeShape(b, plan.Manifest); err != nil {
		return err
	}
	plan.Writes = []TextWrite{{WriteID: x.Write, FileID: x.Document, Text: string(b), MIME: "application/json"}}
	return nil
}
