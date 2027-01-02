package project

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

// Keep the image edit off the shot's video workbench. A receipt can arrive
// after the user changes the shot, but it must not replace the current image.
func frameObject(object string) bool {
	return strings.HasPrefix(object, "frame/") && (strings.Count(object, "/") == 3 || strings.Count(object, "/") == 1)
}

// Single-film keys are scoped by project. A drama always needs episode and
// scene coordinates, even when the same shot number appears only once.
func imageScope(category, object string) bool {
	if !workObject.MatchString(object) {
		return false
	}
	if category == "ai_short_drama" {
		return lookObject(object) || frameObject(object) && strings.Count(object, "/") == 3
	}
	return (category == "creative_video" || category == "video") && frameObject(object) && strings.Count(object, "/") == 1
}
func frameTarget(category string, d contentObject, object string) (contentObject, string) {
	if !imageScope(category, object) || !frameObject(object) {
		return nil, ""
	}
	switch category {
	case "creative_video":
		return uniqueDramaObject(d["shots"], strings.TrimPrefix(object, "frame/")), "storyboard_file_id"
	case "video":
		return uniqueDramaObject(d["storyboards"], strings.TrimPrefix(object, "frame/")), "image_file_id"
	}
	return frameShot(d, object), "image_file_id"
}

func (s *Service) readFrameRevision(ctx context.Context, p Principal, m Manifest, revisionID string) (contentObject, error) {
	if m.Category == "ai_short_drama" {
		return s.readDramaRevision(ctx, p, m, revisionID)
	}
	if m.Category != "creative_video" && m.Category != "video" {
		return nil, ErrForbidden
	}
	doc, err := s.readTypedDocument(ctx, p, OpenResult{Result: Result{ProjectID: m.ProjectID, RevisionID: revisionID, Manifest: m}}, m.Category)
	if err != nil {
		return nil, err
	}
	return objectOf(doc.Root[m.Category]), nil
}

// A film shot only supplies a single board. Do not interpret arbitrary
// legacy fields or material references as additional candidate images.
func frameInput(category string, shot contentObject) contentObject {
	if shot == nil || category == "ai_short_drama" {
		return shot
	}
	field := "image_file_id"
	if category == "creative_video" {
		field = "storyboard_file_id"
	}
	return contentObject{"image_file_id": shot[field]}
}

func frameShot(d contentObject, object string) contentObject {
	if !frameObject(object) || strings.Count(object, "/") != 3 {
		return nil
	}
	k := strings.Split(object, "/")
	ep := uniqueDramaObject(d["episodes"], k[1])
	scene := uniqueDramaObject(ep["scenes"], k[2])
	return uniqueDramaObject(scene["shots"], k[3])
}

func editableFrame(shot contentObject) bool {
	for _, v := range listOf(shot["selected_versions"]) {
		purpose := str(objectOf(v)["purpose"])
		if purpose == "storyboard" || purpose == "keyframe" {
			return false
		}
	}
	return true
}

// Base images belong to a shot. Never accept a project-wide file ID as
// proof of membership, or treat an actor reference or a mask as a board.
func frameBase(m Manifest, shot contentObject, row map[string]workField, ref workField) bool {
	if shot == nil || !editableFrame(shot) {
		return false
	}
	if ref.Value == "" {
		return ref.FileVersion == "" && row["region"].Value == "" && row["guide"].Value == ""
	}
	for _, f := range m.Files {
		if f.ID != ref.Value || f.Content.VersionID != ref.FileVersion || !guideImage.MatchString(f.Path) || strings.HasPrefix(f.Path, "workbench/mask/") {
			continue
		}
		if shot["image_file_id"] == f.ID || row["generation"].CandidateInputs[ref.FileVersion] != "" {
			return true
		}
		for _, field := range []string{"adopted", "upload"} {
			prior := row[field]
			if prior.Human && (prior.workValue == ref.workValue || prior.FrameHistory[f.ID] == ref.FileVersion) {
				return true
			}
		}
		for _, raw := range listOf(shot["versions"]) {
			version := objectOf(raw)
			if version["purpose"] != "storyboard" {
				continue
			}
			for _, item := range listOf(version["file_refs"]) {
				r := objectOf(item)
				if (r["purpose"] == "image" || r["purpose"] == "storyboard" || r["purpose"] == "preview") && r["file_id"] == f.ID && contentEqual(r["content_ref"], f.Content) {
					return true
				}
			}
		}
	}
	return false
}

func (f *workField) rememberFrame(previous workValue) {
	if previous.Value == "" || previous.FileVersion == "" || f.workValue == previous {
		return
	}
	if f.FrameHistory == nil {
		f.FrameHistory = map[string]string{}
	}
	f.FrameHistory[previous.Value] = previous.FileVersion
}

func (s *Service) prepareFrame(ctx context.Context, p Principal, m Manifest, r CommitRequest) (preparePlan, error) {
	ops := *r.Changes.Workbench
	object := ops[0].Object
	if !imageScope(m.Category, object) {
		return preparePlan{}, ErrForbidden
	}
	if len(ops) == 1 && ops[0].Field == "generation" && ops[0].Action == "edit" {
		// An original receipt may be recovered even if the document advanced.
		w, err := readWorkbench(m)
		if err != nil {
			return preparePlan{}, err
		}
		if !w[object]["source"].Human {
			return preparePlan{}, ErrConflict
		}
		return prepareWorkbench(true)(m, r)
	}
	// A new instruction must explicitly keep or clear an existing region.
	fields := map[string]bool{}
	for _, op := range ops {
		if op.Object != object || op.Action != "edit" {
			return preparePlan{}, ErrInvalid
		}
		switch op.Field {
		case "look_state", "look_version":
			if !lookObject(object) {
				return preparePlan{}, ErrInvalid
			}
			fields[op.Field] = true
		case "source", "prompt", "reference", "guide", "region":
			fields[op.Field] = true
		default:
			return preparePlan{}, ErrInvalid
		}
	}
	if !fields["prompt"] || !fields["reference"] || !fields["source"] {
		return preparePlan{}, ErrInvalid
	}
	plan, err := prepareWorkbench(true)(m, r)
	if err != nil {
		return preparePlan{}, err
	}
	w, err := readWorkbench(plan.Manifest)
	if err != nil {
		return preparePlan{}, err
	}
	row := w[object]
	if guide := row["guide"]; guide.Value != "" {
		if !fields["guide"] || guide.FileVersion == row["reference"].FileVersion || !frameGuide(m, guide) {
			return preparePlan{}, ErrConflict
		}
	}
	doc, ok := crewDocument(m)
	if !ok || !doc.Valid() || doc.VersionID != row["source"].Value || strings.TrimSpace(row["prompt"].Value) == "" {
		return preparePlan{}, ErrConflict
	}
	d, err := s.readFrameRevision(ctx, p, m, r.ExpectedRevisionID)
	if err != nil {
		return preparePlan{}, err
	}
	shot, _ := frameTarget(m.Category, d, object)
	if lookObject(object) {
		owner := lookOwner(d, object)
		state, version := row["look_state"].Value, row["look_version"].Value
		if defaultLookObject(object) && (state != strings.Split(object, "/")[2] || version != defaultLookVersion(owner, state)) {
			return preparePlan{}, ErrConflict
		}
		original, e := lookOriginal(owner, m, state, version)
		if e != nil || !fields["look_state"] || !fields["look_version"] || original != row["reference"].Value || original == "" && (row["guide"].Value != "" || row["region"].Value != "") {
			return preparePlan{}, ErrConflict
		}
	} else if !frameBase(m, frameInput(m.Category, shot), row, row["reference"]) {
		return preparePlan{}, ErrConflict
	}
	if region := row["region"].Value; region != "" {
		if !fields["region"] || row["guide"].Value == "" {
			return preparePlan{}, ErrInvalid
		}
		if _, err := parseFrameRegion(region); err != nil {
			return preparePlan{}, err
		}
		plan.FrameMask = &frameMaskPlan{Object: object, File: newID()}
	} else if fields["region"] {
		delete(row, "mask")
		plan.Manifest.Extensions[workbenchKey], err = json.Marshal(w)
	}
	return plan, err
}

func frameGuide(m Manifest, guide workField) bool {
	for _, f := range m.Files {
		if f.ID == guide.Value && f.Content.VersionID == guide.FileVersion {
			return guideImage.MatchString(f.Path) && !strings.HasPrefix(f.Path, "workbench/candidate/") && !strings.HasPrefix(f.Path, "workbench/mask/")
		}
	}
	return false
}

var guideImage = regexp.MustCompile("(?i)[.](png|jpe?g|webp)$")

type frameRequest struct {
	Project  string `json:"project_id"`
	Expected string `json:"expected_revision_id"`
	Commit   string `json:"commit_id"`
	Changes  struct {
		Frame *frameChoice `json:"set_shot_frame"`
	} `json:"changes"`
}

type frameChoice struct {
	Object  string `json:"object"`
	File    string `json:"file_id"`
	Version string `json:"version_id"`
}

var frameImage = regexp.MustCompile("(?i)[.](png|jpe?g|webp|gif|avif)$")

// Picking a sibling changes the document itself. Only the exact document
// committed by the last human pick from this receipt may replace the source.
func (s *Service) frameSourceCurrent(ctx context.Context, p Principal, doc publicationDocument, object string, row map[string]workField) (bool, error) {
	if doc.File.Content.VersionID == row["source"].Value {
		return true, nil
	}
	chosen, generation := row["adopted"], row["generation"]
	m := doc.Opened.Manifest
	shot, field := frameTarget(m.Category, objectOf(doc.Root[m.Category]), object)
	if !chosen.Human || !ValidID(chosen.Version) || shot[field] != chosen.Value ||
		!slices.Contains(generation.VerifiedOutputs, chosen.FileVersion) {
		return false, nil
	}
	pin, err := pinnedValue(m, "candidate", chosen.Value)
	if err != nil || pin != chosen.workValue {
		return false, nil
	}
	commit, err := loadCommit(ctx, s.db, p.OrganizationID, m.ProjectID, chosen.Version)
	if err != nil {
		return false, err
	}
	if commit.State != "committed" || commit.Result == nil {
		return false, nil
	}
	prior := commit.Result.Manifest
	version, ok := crewDocument(prior)
	if !ok || version != doc.File.Content {
		return false, nil
	}
	w, err := readWorkbench(prior)
	if err != nil {
		return false, err
	}
	return w[object]["generation"].Version == generation.Version && w[object]["adopted"].Version == chosen.Version, nil
}

// Expand the one-shot operation on the server. Never post the full screenplay
// from the browser or use its inline update limit for large productions.
func (s *Service) dashboardFrame(ctx context.Context, p Principal, r frameRequest) (Result, error) {
	if p.ReviewOrigin != "human_interactive" {
		return Result{}, ErrForbidden
	}
	op := r.Changes.Frame
	if op == nil || !frameObject(op.Object) || !workObject.MatchString(op.Object) || !ValidID(op.File) || !ValidID(op.Version) || !ValidID(r.Project) || !ValidID(r.Expected) || !ValidID(r.Commit) {
		return Result{}, ErrInvalid
	}
	if err := writable(ctx, s.db, p, r.Project); err != nil {
		return Result{}, err
	}
	opened, err := s.Open(ctx, p, r.Project, r.Expected)
	if err != nil {
		return Result{}, err
	}
	category := opened.Manifest.Category
	if category != "ai_short_drama" && opened.ProductionPhase != "" {
		return Result{}, ErrConflict
	}
	if opened.ProjectID != r.Project || opened.Manifest.ProjectID != r.Project || opened.RevisionID != r.Expected || !imageScope(category, op.Object) {
		return Result{}, ErrInvalid
	}
	doc, err := s.readTypedDocument(ctx, p, opened, category)
	if err != nil {
		return Result{}, err
	}
	m := doc.Opened.Manifest
	shot, imageKey := frameTarget(category, objectOf(doc.Root[category]), op.Object)
	if shot == nil || !editableFrame(shot) {
		return Result{}, ErrConflict
	}
	w, err := readWorkbench(m)
	if err != nil {
		return Result{}, err
	}
	row := w[op.Object]
	found := false
	for _, f := range m.Files {
		if f.ID == op.File && f.Content.VersionID == op.Version && frameImage.MatchString(f.Path) && !strings.HasPrefix(f.Path, "workbench/mask/") {
			found = true
			break
		}
	}
	if !found {
		return Result{}, ErrConflict
	}
	for key, other := range w {
		if _, generated := other["generation"].CandidateInputs[op.Version]; !generated {
			continue
		}
		var receipt previewReceipt
		if json.Unmarshal([]byte(row["generation"].Value), &receipt) != nil || !ValidID(receipt.Revision) || (receipt.Status != "completed" && receipt.Status != "succeeded") {
			return Result{}, ErrConflict
		}
		matches := false
		for _, output := range receipt.Outputs {
			if output.ID == "vfa1_"+op.Version {
				matches = true
				break
			}
		}
		previous, _, err := revision(ctx, s.db, p.OrganizationID, r.Project, receipt.Revision)
		if err != nil {
			return Result{}, err
		}
		k := strings.Split(op.Object, "/")
		scope := CrewAssignment{TargetKey: k[len(k)-1]}
		if len(k) == 4 {
			scope.EpisodeKey, scope.SceneKey = k[1], k[2]
		}
		choice := workField{workValue: workValue{Value: op.File, FileVersion: op.Version}}
		// Older receipts only pinned the last archived candidate.
		verified := slices.Contains(row["generation"].VerifiedOutputs, op.Version) || row["candidate"].workValue == choice.workValue
		if !matches || !verified || key != op.Object || !crewWorkCurrent(scope, previous, m, false) ||
			!frameBase(m, frameInput(m.Category, shot), row, row["reference"]) || !previewSelectable(m, w, key, choice) {
			return Result{}, ErrConflict
		}
		current, err := s.frameSourceCurrent(ctx, p, doc, key, row)
		if err != nil {
			return Result{}, err
		}
		if !current {
			return Result{}, ErrConflict
		}
	}
	if category != "ai_short_drama" {
		// A project reference is not a selectable storyboard. Explicit uploads,
		// pinned history and receipt-verified candidates can belong to this shot.
		if !frameBase(m, frameInput(category, shot), row, workField{workValue: workValue{Value: op.File, FileVersion: op.Version}}) {
			return Result{}, ErrConflict
		}
	}
	// A supplied board can be the only image of a shot. Confirm it once,
	// without changing the document version or taking over an existing pin.
	confirm := shot[imageKey] == op.File
	chosen := workField{workValue: workValue{Value: op.File, FileVersion: op.Version}, Human: true, Version: r.Commit, FrameHistory: row["adopted"].FrameHistory}
	if row == nil {
		row = map[string]workField{}
		w[op.Object] = row
	}
	if confirm && (row["adopted"].Human || opened.ProductionPhase != "") {
		return Result{}, ErrConflict
	}
	previous, _ := pinnedValue(m, "reference", str(shot[imageKey]))
	chosen.rememberFrame(previous)
	row["adopted"] = chosen
	expanded := CommitRequest{ProjectID: r.Project, ExpectedRevisionID: r.Expected, CommitID: r.Commit, Changes: &Changes{}}
	if confirm {
		prefix := "shot/"
		if category == "video" {
			prefix = "board/"
		}
		object := prefix + strings.TrimPrefix(op.Object, "frame/")
		if _, ok := independentFrame(m, objectOf(doc.Root[category]), object, w, nil); !ok {
			return Result{}, ErrConflict
		}
	} else {
		shot[imageKey] = op.File
		expanded, err = doc.commit(r.Commit)
		if err != nil {
			return Result{}, err
		}
	}
	return s.commitPrepared(ctx, p, expanded, r, false, func(old Manifest, req CommitRequest) (preparePlan, error) {
		plan, err := changedWithInlineLimit(old, req, MaxManifestBytes)
		if err != nil {
			return preparePlan{}, err
		}
		if plan.Manifest.Extensions == nil {
			plan.Manifest.Extensions = map[string]json.RawMessage{}
		}
		plan.Manifest.Extensions[workbenchKey], err = json.Marshal(w)
		return plan, err
	})
}

// A later director or MCP update may carry the user's choice forward, but
// cannot replace it or adopt a generated frame on the user's behalf.
func protectFrameEdits(before, after contentObject, old Manifest) error {
	if old.Category != "ai_short_drama" {
		return nil
	}
	w, err := readWorkbench(old)
	if err != nil {
		return err
	}
	if err := protectPersonalSelection(w, old.Category, after); err != nil {
		return err
	}
	// Masks are internal editing data, including after clearing a selection.
	masks := map[string]bool{}
	generated := map[string]bool{}
	for key, row := range w {
		if frameObject(key) {
			for version := range row["generation"].CandidateInputs {
				generated[version] = true
			}
		}
	}
	for _, f := range old.Files {
		if strings.HasPrefix(f.Path, "workbench/mask/") {
			masks[f.ID] = true
		}
	}
	if len(masks) > 0 {
		for _, owner := range dramaOwners(after) {
			if masks[str(owner["image_file_id"])] {
				return ErrForbidden
			}
		}
	}
	if len(generated) > 0 {
		for _, f := range old.Files {
			if generated[f.Content.VersionID] {
				masks[f.ID] = true
			}
		}
		for _, e := range listOf(after["episodes"]) {
			ep := objectOf(e)
			for _, s := range listOf(ep["scenes"]) {
				scene := objectOf(s)
				for _, item := range listOf(scene["shots"]) {
					shot := objectOf(item)
					id := str(shot["image_file_id"])
					if masks[id] && str(frameShot(before, strings.Join([]string{"frame", str(ep["key"]), str(scene["key"]), str(shot["key"])}, "/"))["image_file_id"]) != id {
						return ErrForbidden
					}
				}
			}
		}
	}
	for key, row := range w {
		if defaultLookObject(key) {
			if err := protectDefaultLook(before, after, key, row); err != nil {
				return err
			}
			continue
		}
		if !frameObject(key) {
			continue
		}
		current := str(frameShot(before, key)["image_file_id"])
		file := str(frameShot(after, key)["image_file_id"])
		if row["adopted"].Human && (current != file || editableFrame(frameShot(before, key)) && !editableFrame(frameShot(after, key))) {
			return ErrForbidden
		}
		if current != file && file != "" && file == row["candidate"].Value {
			return ErrForbidden
		}
	}
	return nil
}

// Reject machine replacement of a human choice, including removal of its
// shot. An image receipt alone never authorizes a director to adopt it.
func protectFilmFrames(old, next Manifest, data []byte) error {
	if old.Category != "creative_video" && old.Category != "video" || len(old.Extensions[workbenchKey]) == 0 {
		return nil
	}
	w, err := readWorkbench(old)
	if err != nil {
		return err
	}
	var root contentObject
	var body contentObject
	generated := map[string]bool{}
	for object, row := range w {
		if !imageScope(old.Category, object) {
			continue
		}
		if body == nil {
			if json.Unmarshal(data, &root) != nil {
				return ErrConflict
			}
			body = objectOf(root[old.Category])
			if body == nil {
				return ErrConflict
			}
		}
		for v := range row["generation"].CandidateInputs {
			generated[v] = true
		}
		if choice := row["adopted"]; choice.Human {
			shot, field := frameTarget(old.Category, body, object)
			if shot == nil || choice.Value != str(shot[field]) {
				return ErrForbidden
			}
		}
	}
	if old.Category == "creative_video" {
		if err := protectPersonalSelection(w, old.Category, body); err != nil {
			return err
		}
	}
	if body == nil {
		return nil
	}
	files := map[string]File{}
	for _, f := range next.Files {
		files[f.ID] = f
	}
	list, field := "shots", "storyboard_file_id"
	if old.Category == "video" {
		list, field = "storyboards", "image_file_id"
	}
	for _, raw := range listOf(body[list]) {
		shot := objectOf(raw)
		file := files[str(shot[field])]
		choice := w["frame/"+str(shot["key"])]["adopted"]
		if strings.HasPrefix(file.Path, "workbench/mask/") ||
			(choice.Human && (choice.Value != file.ID || choice.FileVersion != file.Content.VersionID)) ||
			(generated[file.Content.VersionID] && !choice.Human) {
			return ErrForbidden
		}
	}
	return nil
}
