package project

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const sourceWorkKey = "studio.source_work"

func validateSourceWork(m Manifest, r CreateRequest) error {
	source := r.SourceWork
	if source == nil || !ValidID(source.RevisionID) || source.ProjectID != m.ProjectID || !workObject.MatchString(source.Object) {
		return ErrInvalid
	}
	board, err := readWorkbench(m)
	if err != nil {
		return err
	}
	row := board[source.Object]
	switch {
	case m.Category == "script" && r.Category == "ai_short_drama":
		if !ValidID(row["prompt"].Version) || !row["final"].Human || row["final"].Value != row["prompt"].Version || strings.TrimSpace(row["prompt"].Value) == "" {
			return ErrConflict
		}
	case m.Category == "music" && r.Category == "creative_video" && r.ProductionFormat == "mv":
		current := row["selected"]
		if !current.Human || current.Value == "" {
			return ErrConflict
		}
		for _, f := range m.Files {
			if f.ID == current.Value && f.Content.Valid() && current.FileVersion == f.Content.VersionID {
				return nil
			}
		}
		return ErrConflict
	default:
		return ErrInvalid
	}
	return nil
}

// The normal source check also validates the entire ContentRef and audio
// metadata against the same accessible revision, including the file ID.
func matchHandoffAudio(raw json.RawMessage, source contentObject, origin Manifest) error {
	var ref SourceWork
	if json.Unmarshal(raw, &ref) != nil || ref.ProjectID != origin.ProjectID ||
		ref.ProjectID != str(source["project_id"]) || ref.RevisionID != str(source["revision_id"]) ||
		!ValidID(ref.RevisionID) || !workObject.MatchString(ref.Object) || origin.Category != "music" {
		return contentError("music_source", "source project or revision differs from the MV handoff")
	}
	board, err := readWorkbench(origin)
	if err != nil {
		return err
	}
	selected := board[ref.Object]["selected"]
	if !selected.Human || !ValidID(selected.Value) || !ValidID(selected.FileVersion) ||
		selected.Value != str(source["file_id"]) || selected.FileVersion != str(objectOf(source["content_ref"])["version_id"]) {
		return contentError("music_source", "use the selected audio of the handed-off song")
	}
	return nil
}

const workbenchKey = "studio.workbench"

// A directly imported track belongs to the MV, independently of per-shot
// image references. Use the normal fixed project file and rights workflow.
const mvAudioObject = "mv/soundtrack"

func importedTrack(m Manifest) (workField, error) {
	board, err := readWorkbench(m)
	if err != nil {
		return workField{}, err
	}
	track := board[mvAudioObject]["reference"]
	if track.Version == "" {
		return workField{}, nil
	}
	if !track.Human || m.Category != "creative_video" || string(m.Extensions[productionFormatKey]) != `"mv"` ||
		len(m.Extensions[sourceWorkKey]) != 0 || !ValidID(track.Value) || !ValidID(track.FileVersion) {
		return workField{}, ErrConflict
	}
	return track, nil
}

var productionFormats = map[string][]string{
	"ai_short_drama": {"film", "short_drama", "series", "short_film"},
	"script":         {"original", "adapt", "batch", "polish"},
	"creative_video": {"mv", "dance", "ad", "talk"},
	"music":          {"song", "album", "score"},
	"image":          {"poster", "art", "photo"},
}
var workObject = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}(/[A-Za-z0-9_-]{1,128}){0,4}$`)

// Base is the field version observed by the author, independently of the
// project CAS. A draft may only initialize a field that has never been set.
type WorkbenchChange struct {
	Object     string  `json:"object"`
	Field      string  `json:"field"`
	Action     string  `json:"action"`
	Base       string  `json:"base,omitempty"`
	Value      *string `json:"value,omitempty"`
	Reason     string  `json:"reason,omitempty"`
	Impact     string  `json:"impact,omitempty"`
	Suggestion string  `json:"suggestion,omitempty"`
	SHA256     string  `json:"sha256,omitempty"`
	TaskID     string  `json:"task_id,omitempty"`
}
type workValue struct {
	Value       string `json:"value"`
	FileVersion string `json:"file_version,omitempty"`
}
type workSuggestion struct {
	workValue
	ID     string `json:"id"`
	Base   string `json:"base"`
	Reason string `json:"reason"`
	Impact string `json:"impact"`
}
type workField struct {
	// Imported previews have no generation receipt and never replace an input.
	OriginalHistory map[string]string `json:"original_history,omitempty"`
	// Previously uploaded or adopted frame IDs pinned to their original versions.
	FrameHistory map[string]string `json:"frame_history,omitempty"`
	// Only populated on generation by the server when a result is archived.
	CandidateInputs map[string]string `json:"candidate_inputs,omitempty"`
	// Unlike CandidateInputs, these verified originals belong only to the current receipt.
	VerifiedOutputs []string `json:"verified_outputs,omitempty"`
	workValue
	Version     string           `json:"version"`
	Human       bool             `json:"human"`
	Suggestions []workSuggestion `json:"suggestions,omitempty"`
	KeptAgainst []string         `json:"kept_against,omitempty"`
}
type workbench map[string]map[string]workField

func readWorkbench(m Manifest) (workbench, error) {
	w := workbench{}
	if raw, ok := m.Extensions[workbenchKey]; ok && (json.Unmarshal(raw, &w) != nil || w == nil) {
		return nil, ErrInvalid
	}
	return w, nil
}

func checkWorkbenchFiles(previous, next Manifest, pending map[string]bool) error {
	data, err := readWorkbench(previous)
	if err != nil {
		return err
	}
	if _, ok := data[mvAudioObject]; ok && string(next.Extensions[productionFormatKey]) != `"mv"` {
		return ErrConflict
	}
	files := map[string]string{}
	for _, f := range next.Files {
		if !pending[f.ID] {
			files[f.ID] = f.Content.VersionID
		}
	}
	for object, row := range data {
		keys := []string{"reference", "selected", "candidate"}
		if original := row["imported_take"]; original.FileVersion != "" {
			keys = append(keys, "imported_take")
			for id, version := range original.OriginalHistory {
				if version == "" || files[id] != version {
					return ErrConflict
				}
			}
		}
		if dramaImage(object) {
			keys = append(keys, "adopted", "upload", "guide", "mask")
		}
		for _, key := range keys {
			current := row[key]
			if current.Value != "" && (current.FileVersion == "" || files[current.Value] != current.FileVersion) {
				return ErrConflict
			}
		}
	}
	return nil
}

func pinnedValue(m Manifest, field, value string) (workValue, error) {
	v := workValue{Value: value}
	if !utf8.ValidString(value) || strings.ContainsRune(value, 0) || len(value) > 1<<20 {
		return v, ErrInvalid
	}
	if (field == "reference" || field == "selected" || field == "candidate") && value != "" {
		for _, f := range m.Files {
			if f.ID == value && f.Content.Valid() {
				v.FileVersion = f.Content.VersionID
				return v, nil
			}
		}
		return v, ErrInvalid
	}
	return v, nil
}

// Remember declined alternatives only for this field's current value.
// A new reason or a new task does not make the same replacement a new choice.
func (v workValue) proposalKey() string {
	b, _ := json.Marshal(v)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (f *workField) apply(m Manifest, c WorkbenchChange, id string, human bool) error {
	if !human && c.Action != "draft" && c.Action != "suggest" {
		return ErrForbidden
	}
	if c.SHA256 != "" || c.TaskID != "" {
		return ErrInvalid
	}
	if c.Base != f.Version {
		return ErrConflict
	}
	if c.Action != "suggest" && (c.Reason != "" || c.Impact != "") {
		return ErrInvalid
	}
	switch c.Action {
	case "draft", "edit", "suggest":
		if c.Value == nil || c.Suggestion != "" {
			return ErrInvalid
		}
		field := c.Field
		if field == "imported_take" || dramaImage(c.Object) && (field == "upload" || field == "guide") {
			field = "reference"
		}
		v, err := pinnedValue(m, field, *c.Value)
		if err != nil {
			return err
		}
		if c.Action == "draft" && (f.Version != "" || strings.TrimSpace(v.Value) == "" || c.Field == "selected") {
			return ErrConflict
		}
		if c.Action == "suggest" {
			if f.Version == "" || !validText(c.Reason) || !validText(c.Impact) || v == f.workValue {
				return ErrInvalid
			}
			// A repeated suggestion does not invalidate other changes in this commit.
			if slices.Contains(f.KeptAgainst, v.proposalKey()) || slices.ContainsFunc(f.Suggestions, func(s workSuggestion) bool {
				return s.Base == f.Version && s.workValue == v
			}) {
				return nil
			}
			if len(f.Suggestions) >= 32 {
				// Older alternatives remain in their original revisions.
				f.Suggestions = slices.DeleteFunc(f.Suggestions, func(s workSuggestion) bool { return s.Base != f.Version })
				if len(f.Suggestions) >= 32 {
					return ErrConflict
				}
			}
			f.Suggestions = append(f.Suggestions, workSuggestion{v, id, c.Base, c.Reason, c.Impact})
			return nil
		}
		f.workValue = v
		f.KeptAgainst = nil
		f.Human = c.Action == "edit"
	case "keep", "adopt":
		if c.Value != nil || !ValidID(c.Suggestion) {
			return ErrInvalid
		}
		for i, s := range f.Suggestions {
			if s.ID != c.Suggestion {
				continue
			}
			if s.Base != f.Version && c.Action == "adopt" {
				return ErrConflict
			}
			if c.Action == "keep" && s.Base == f.Version {
				// Keeping this text leaves all other choices, finalized scripts
				// and generated previews on their original input version.
				f.Human = true
				f.KeptAgainst = append(f.KeptAgainst, s.workValue.proposalKey())
				f.Suggestions = slices.DeleteFunc(f.Suggestions, func(other workSuggestion) bool {
					return other.Base == s.Base && other.workValue == s.workValue
				})
				return nil
			}
			if c.Action == "adopt" {
				v, err := pinnedValue(m, c.Field, s.Value)
				if err != nil || v != s.workValue {
					return ErrConflict
				}
				f.workValue = v
				f.KeptAgainst = nil
			}
			f.Suggestions = append(f.Suggestions[:i], f.Suggestions[i+1:]...)
			if s.Base != f.Version {
				return nil
			} // Discarding an obsolete suggestion never rebases any other.
			f.Human = true
			f.Version = id
			return nil
		}
		return ErrConflict
	default:
		return ErrInvalid
	}
	f.Version = id
	return nil
}

// Film approval binds the original server commit. A general draft save
// must not replace the head of an active formal production.
func productionPhase(ctx context.Context, q queryer, org, id, revision string) (string, error) {
	var phase string
	err := q.QueryRow(ctx, `SELECT COALESCE((SELECT plan->'film'->>'phase' FROM studio.project_commits WHERE organization_id=$1 AND project_id=$2 AND revision_id=$3 AND state='committed' AND plan ? 'film'),'')`, org, id, revision).Scan(&phase)
	return phase, err
}

// Same ordered field versions as Dashboard inputVersions. Editorial notes,
// task status and changes to other objects do not invalidate this preview.
func generationInputs(category string, row map[string]workField) string {
	keys := []string{"prompt", "reference", "selected"}
	switch category {
	case "image":
		keys = append(keys, "subject", "composition", "style", "region")
	case "music":
		keys = append(keys, "lyrics", "structure", "voice", "mix")
	case "creative_video", "video", "ai_short_drama":
		first := "brief"
		if category == "ai_short_drama" {
			first = "scene"
		}
		keys = append(keys, first, "cast", "board", "camera", "lighting", "sound", "retake")
	default:
		return ""
	}
	for i, k := range keys {
		keys[i] = row[k].Version
	}
	return strings.Join(keys, "|")
}

var (
	imageOrder = regexp.MustCompile(`^image_order_[0-9a-f]{32}$`)
	videoOrder = regexp.MustCompile(`^video_order_[0-9a-f]{32}$`)
	imageTask  = regexp.MustCompile(`^imgtask-[0-9a-f]{16}$`)
	videoTask  = regexp.MustCompile(`^(video_task_[0-9a-f]{32}|vec-[0-9]{14}-[0-9]{4,})$`)
)

// An order is the run stored by Artifact. Keep the public task for status
// queries and require the exact order returned for that task and output.
func (r previewReceipt) matchesSource(src Source) bool {
	if src.Kind != "task_output" || src.RunID == "" || r.Task == "" {
		return false
	}
	if r.Order == "" {
		return !imageOrder.MatchString(src.RunID) && !videoOrder.MatchString(src.RunID) && (src.RunID == r.Task || src.TaskID == r.Task)
	}
	if src.RunID != r.Order {
		return false
	}
	switch src.ServiceID {
	case "image", "image-mcp":
		return imageOrder.MatchString(r.Order) && imageTask.MatchString(r.Task)
	case "video", "video-mcp":
		return videoOrder.MatchString(r.Order) && videoTask.MatchString(r.Task)
	}
	return false
}

type previewReceipt struct {
	Order    string `json:"orderId"`
	Task     string `json:"taskId"`
	Revision string `json:"revision"`
	Versions string `json:"versions"`
	Status   string `json:"status"`
	Outputs  []struct {
		ID     string `json:"artifactId"`
		SHA256 string `json:"sha256"`
	} `json:"outputs"`
}

func (s *Service) previewInputs(ctx context.Context, p Principal, r CommitRequest, op WorkbenchChange, src Source) (string, error) {
	return resolvePreviewInputs(r.ExpectedRevisionID, op, src, func(id string) (Manifest, error) {
		m, _, err := revision(ctx, s.db, p.OrganizationID, r.ProjectID, id)
		return m, err
	})
}

// Bind a generated MV candidate to the song that was in use at submission.
// The short legacy receipt can still be archived using its immutable revision.
func previewInputsFor(m Manifest, row map[string]workField) string {
	inputs := generationInputs(m.Category, row)
	var source SourceWork
	if m.Category == "creative_video" && json.Unmarshal(m.Extensions[sourceWorkKey], &source) == nil && ValidID(source.RevisionID) {
		inputs += "|" + source.RevisionID
	}
	return inputs
}

func resolvePreviewInputs(expected string, op WorkbenchChange, src Source, load func(string) (Manifest, error)) (string, error) {
	current, err := load(expected)
	if err != nil {
		return "", err
	}
	board, err := readWorkbench(current)
	if err != nil {
		return "", err
	}
	field := board[op.Object]["generation"]
	var receipt previewReceipt
	if !field.Human || json.Unmarshal([]byte(field.Value), &receipt) != nil ||
		receipt.Task != op.TaskID || !ValidID(receipt.Revision) || (receipt.Status != "completed" && receipt.Status != "succeeded") {
		return "", ErrConflict
	}
	if !receipt.matchesSource(src) {
		return "", ErrForbidden
	}
	for _, output := range receipt.Outputs {
		if output.ID != *op.Value || output.SHA256 != op.SHA256 {
			continue
		}
		source, err := load(receipt.Revision)
		if err != nil {
			return "", err
		}
		original, err := readWorkbench(source)
		if err != nil {
			return "", err
		}
		row := original[op.Object]
		if dramaImage(op.Object) {
			doc, ok := crewDocument(source)
			if !imageScope(source.Category, op.Object) || !ok || !doc.Valid() || row["source"].Value != doc.VersionID ||
				!row["source"].Human || !row["reference"].Human || !row["prompt"].Human || (!ValidID(row["reference"].FileVersion) && !(row["reference"].Value == "" && ((lookObject(op.Object) && row["look_state"].Human) ||
				(frameObject(op.Object) && ValidID(row["source"].Version) && row["source"].Version == row["reference"].Version && row["source"].Version == row["prompt"].Version && row["guide"].Value == "" && row["region"].Value == "")))) {
				return "", ErrConflict
			}
		}
		if rangeObject(source.Category, op.Object) {
			if op.Field != "candidate" || !validCrewDigest(receipt.Versions) || len(receipt.Outputs) != 1 {
				return "", ErrConflict
			}
			// The locked attachment below checks this stamp against the
			// original revision, even when the current shot has changed.
			return receipt.Versions, nil
		}
		if shotFrameKey(source.Category, op.Object) != "" && slices.ContainsFunc(source.DomainDocuments, func(d DomainDocument) bool { return d.Type == "project-content" }) {
			inputs := independentInputs(source, original, op.Object)
			if op.Field != "candidate" || strings.TrimSpace(row["prompt"].Value) == "" || inputs == "" || inputs != receipt.Versions {
				return "", ErrConflict
			}
			return inputs, nil
		}
		if strings.TrimSpace(row["prompt"].Value) == "" || receipt.Versions == "" ||
			(previewInputsFor(source, row) != receipt.Versions && generationInputs(source.Category, row) != receipt.Versions) {
			return "", ErrConflict
		}
		return previewInputsFor(source, row), nil
	}
	return "", ErrConflict
}

func previewSelectable(m Manifest, w workbench, object string, choice workField) bool {
	version := choice.FileVersion
	if version == "" {
		return choice.Value == ""
	}
	row := w[object]
	generation := row["generation"]
	if inputs, ok := generation.CandidateInputs[version]; ok {
		// The first switch pins every legacy stamp to the original mix.
		current := previewInputsFor(m, row)
		if inputs == "" {
			return false
		}
		if inputs == current || inputs == generationInputs(m.Category, row) {
			return true
		}
		// A manual pick changes the selected stamp. Only siblings verified against
		// this receipt can reuse the original stamp, never a new task or a clear.
		selected := row["selected"]
		if dramaImage(object) || !generation.Human || !selected.Human || selected.FileVersion == "" ||
			!slices.Contains(generation.VerifiedOutputs, version) || !slices.Contains(generation.VerifiedOutputs, selected.FileVersion) ||
			generation.CandidateInputs[selected.FileVersion] != inputs {
			return false
		}
		if pinned, err := pinnedValue(m, "selected", selected.Value); err != nil || pinned != selected.workValue {
			return false
		}
		original := strings.Split(inputs, "|")
		if len(original) < 3 {
			return false
		}
		original[2] = selected.Version
		return strings.Join(original, "|") == current
	}
	for _, row := range w {
		if _, ok := row["generation"].CandidateInputs[version]; ok {
			return false
		}
	}
	// Old workbench outputs lack a verified basis. Ordinary imported media
	// can still be selected and previously selected versions stay intact.
	for _, f := range m.Files {
		if f.ID == choice.Value {
			return !strings.HasPrefix(f.Path, "workbench/candidate/") && !strings.HasPrefix(f.Path, "workbench/selected/")
		}
	}
	return false
}

func (s *Service) dashboardWorkbench(ctx context.Context, p Principal, r CommitRequest) (Result, error) {
	ops := *r.Changes.Workbench
	if len(ops) == 1 && ops[0].Field == "selected" && ops[0].Action == "edit" && strings.HasPrefix(ops[0].Object, "shot/") {
		return s.commitPreparedTx(ctx, p, r, r, false, func(tx pgx.Tx, m Manifest, req CommitRequest) (preparePlan, error) {
			return s.selectPersonalClip(ctx, tx, p, m, req)
		})
	}
	if slices.ContainsFunc(ops, func(op WorkbenchChange) bool { return dramaImage(op.Object) }) {
		if len(ops) != 1 || ops[0].Action != "attach" {
			return s.commitWithPreparation(ctx, p, r, false, func(m Manifest, req CommitRequest) (preparePlan, error) { return s.prepareFrame(ctx, p, m, req) })
		}
		if ops[0].Field != "candidate" && ops[0].Field != "upload" {
			return Result{}, ErrForbidden
		}
	}
	if len(ops) != 1 || ops[0].Action != "attach" {
		if slices.ContainsFunc(ops, func(op WorkbenchChange) bool { return op.Object == mvAudioObject }) {
			return Result{}, ErrForbidden
		}
		return s.commitWithPreparation(ctx, p, r, false, prepareWorkbench(true))
	}
	op := ops[0]
	frameUpload := dramaImage(op.Object) && op.Field == "upload"
	original := op.Field == "imported_take"
	if op.Value == nil || !ValidID(r.ProjectID) || !ValidID(r.ExpectedRevisionID) || !ValidID(r.CommitID) || !strings.HasPrefix(*op.Value, "vfa1_") || !ValidID(strings.TrimPrefix(*op.Value, "vfa1_")) ||
		len(op.SHA256) != 64 || strings.Trim(op.SHA256, "0123456789abcdef") != "" || op.Field != "reference" && op.Field != "selected" && op.Field != "candidate" && !frameUpload && !original {
		return Result{}, ErrInvalid
	}
	if err := writable(ctx, s.db, p, r.ProjectID); err != nil {
		return Result{}, err
	}
	resolver, ok := s.content.(interface {
		ResolveDeliveryMedia(context.Context, Principal, string, string) (ContentVersion, error)
	})
	if !ok {
		return Result{}, ErrDependency
	}
	v, err := resolver.ResolveDeliveryMedia(ctx, p, r.ProjectID, *op.Value)
	if err != nil {
		return Result{}, err
	}
	ext := map[string]string{"image/png": "png", "image/jpeg": "jpg", "image/webp": "webp", "audio/wav": "wav", "audio/mpeg": "mp3", "audio/mp4": "m4a", "video/mp4": "mp4", "video/webm": "webm"}[v.MIME]
	if ext == "" || v.SchemaVersion != 2 || !v.ContentRef.Valid() || v.Size <= 0 || v.OrganizationID != p.OrganizationID || v.CreatedBy != p.SubjectID || v.Source.ProjectID != r.ProjectID || "vfa1_"+v.VersionID != *op.Value || v.SHA256 != op.SHA256 {
		return Result{}, ErrForbidden
	}
	if op.Object == mvAudioObject && (op.Field != "reference" || v.Size > 64<<20 || (v.MIME != "audio/mpeg" && v.MIME != "audio/wav")) {
		return Result{}, ErrInvalid
	}
	var inputs string
	if frameUpload && (!strings.HasPrefix(v.MIME, "image/") || v.Size > 64<<20) {
		return Result{}, ErrInvalid
	}
	if original && !ownImport(v, v.ContentRef, p, r.ProjectID) {
		return Result{}, ErrForbidden
	}
	generated := op.Field != "reference" && !frameUpload && !original
	if generated {
		if op.TaskID == "" || v.Source.Kind != "task_output" || v.Source.RunID == "" || (v.Source.RunID != op.TaskID && v.Source.TaskID != op.TaskID && !imageOrder.MatchString(v.Source.RunID) && !videoOrder.MatchString(v.Source.RunID)) {
			return Result{}, ErrForbidden
		}
		inputs, err = s.previewInputs(ctx, p, r, op, v.Source)
		if err != nil {
			return Result{}, err
		}
	} else if op.TaskID != "" || v.Source != (Source{Kind: "user_import", ProjectID: r.ProjectID}) {
		return Result{}, ErrForbidden
	}
	return s.commitPreparedTx(ctx, p, r, r, false, func(tx pgx.Tx, m Manifest, req CommitRequest) (preparePlan, error) {
		if original {
			frame := shotFrameKey(m.Category, op.Object)
			if frame == "" {
				return preparePlan{}, ErrInvalid
			}
			root, err := s.readFrameRevision(ctx, p, m, req.ExpectedRevisionID)
			if err != nil {
				return preparePlan{}, err
			}
			if shot, _ := frameTarget(m.Category, root, frame); shot == nil {
				return preparePlan{}, ErrConflict
			}
		}
		if frameUpload {
			if !imageScope(m.Category, op.Object) {
				return preparePlan{}, ErrForbidden
			}
			d, err := s.readFrameRevision(ctx, p, m, req.ExpectedRevisionID)
			if err != nil {
				return preparePlan{}, err
			}
			shot, _ := frameTarget(m.Category, d, op.Object)
			if lookObject(op.Object) {
				if lookOwner(d, op.Object) == nil {
					return preparePlan{}, ErrConflict
				}
			} else if shot == nil || !editableFrame(shot) {
				return preparePlan{}, ErrConflict
			}
		}
		if generated {
			provider := map[string]string{"music": "music", "image": "image", "creative_video": "video", "ai_short_drama": "video", "video": "video"}[m.Category]
			if imageScope(m.Category, op.Object) {
				provider = "image"
			}
			if provider == "" || !strings.HasPrefix(v.MIME, map[string]string{"music": "audio", "image": "image", "video": "video"}[provider]+"/") || v.Source.ServiceID != provider && v.Source.ServiceID != provider+"-mcp" {
				return preparePlan{}, ErrForbidden
			}
			w, err := readWorkbench(m)
			if err != nil {
				return preparePlan{}, err
			}
			if provider == "video" && slices.ContainsFunc(m.DomainDocuments, func(d DomainDocument) bool { return d.Type == "project-content" }) {
				var receipt previewReceipt
				if op.Field != "candidate" || json.Unmarshal([]byte(w[op.Object]["generation"].Value), &receipt) != nil || !ValidID(receipt.Revision) {
					return preparePlan{}, ErrForbidden
				}
				original, _, err := revision(ctx, tx, p.OrganizationID, r.ProjectID, receipt.Revision)
				if err != nil {
					return preparePlan{}, err
				}
				if original.Category != m.Category {
					return preparePlan{}, ErrForbidden
				}
				if rangeObject(m.Category, op.Object) {
					spec, e := s.independentRange(ctx, tx, p, original, receipt.Revision, op.Object)
					if e != nil {
						return preparePlan{}, e
					}
					if spec == nil || inputs != spec.Versions {
						return preparePlan{}, ErrForbidden
					}
				} else {
					version, err := s.independentShot(ctx, tx, p, original, receipt.Revision, op.Object)
					if err != nil {
						return preparePlan{}, err
					}
					if version == "" || !strings.HasSuffix(inputs, "|"+version) {
						return preparePlan{}, ErrForbidden
					}
				}
				for key, row := range w {
					if key != op.Object && row["generation"].CandidateInputs[v.VersionID] != "" {
						return preparePlan{}, ErrConflict
					}
				}
			}
			field := w[op.Object]["generation"]
			if field.CandidateInputs == nil {
				field.CandidateInputs = make(map[string]string)
			}
			if previous, ok := field.CandidateInputs[v.VersionID]; ok && previous != inputs {
				return preparePlan{}, ErrConflict
			}
			field.CandidateInputs[v.VersionID] = inputs
			if !lookObject(op.Object) && !slices.Contains(field.VerifiedOutputs, v.VersionID) {
				field.VerifiedOutputs = append(field.VerifiedOutputs, v.VersionID)
			}
			w[op.Object]["generation"] = field
			m.Extensions[workbenchKey], err = json.Marshal(w)
			if err != nil {
				return preparePlan{}, ErrInvalid
			}
			run := RunRef{ServiceID: v.Source.ServiceID, RunID: v.Source.RunID}
			if !slices.Contains(m.RunRefs, run) {
				m.RunRefs = append(slices.Clone(m.RunRefs), run)
			}
		}
		fileID := ""
		for _, f := range m.Files {
			if f.Content == v.ContentRef {
				if original && !strings.HasSuffix(strings.ToLower(f.Path), ".mp4") {
					return preparePlan{}, ErrConflict
				}
				fileID = f.ID
				break
			}
		}
		if fileID == "" {
			fileID = newID()
			role := op.Field
			if original {
				role = "video"
			}
			m.Files = append(slices.Clone(m.Files), File{ID: fileID, Path: "workbench/" + op.Field + "/" + v.VersionID + "." + ext, Role: role, Content: v.ContentRef})
		}
		local := op
		local.Action = "edit"
		local.Value = &fileID
		local.SHA256 = ""
		local.TaskID = ""
		changes := *req.Changes
		changes.Workbench = &[]WorkbenchChange{local}
		req.Changes = &changes
		return prepareWorkbenchWrite(true, original)(m, req)
	})
}

// First to shoot is scoped to a scene for drama, or the entire creative film.
// Only check a changed scope so earlier drafts can still be opened and corrected.
func firstShotScope(category, object string) string {
	if !strings.HasPrefix(object, "shot/") {
		return ""
	}
	if category == "creative_video" && strings.Count(object, "/") == 1 {
		return "shot/"
	}
	if category == "ai_short_drama" && strings.Count(object, "/") == 3 {
		return object[:strings.LastIndexByte(object, '/')+1]
	}
	return ""
}

func prepareWorkbench(human bool) func(Manifest, CommitRequest) (preparePlan, error) {
	return prepareWorkbenchWrite(human, false)
}

// Only dashboardWorkbench can supply a verified user import for this shot.
func prepareWorkbenchWrite(human, original bool) func(Manifest, CommitRequest) (preparePlan, error) {
	return func(m Manifest, r CommitRequest) (preparePlan, error) {
		c := r.Changes
		if c == nil || c.Workbench == nil || len(*c.Workbench) == 0 || len(*c.Workbench) > 128 || *c != (Changes{Workbench: c.Workbench}) || r.Manifest != nil || len(r.Reselected) > 0 {
			return preparePlan{}, ErrInvalid
		}
		if productionFormats[m.Category] == nil && m.Category != "video" {
			return preparePlan{}, ErrInvalid
		}
		w, err := readWorkbench(m)
		if err != nil {
			return preparePlan{}, err
		}
		seen := map[[2]string]bool{}
		firstByScope := map[string]bool{}
		for _, op := range *c.Workbench {
			k := [2]string{op.Object, op.Field}
			if !workObject.MatchString(op.Object) || !tokenPattern.MatchString(op.Field) || seen[k] {
				return preparePlan{}, ErrInvalid
			}
			seen[k] = true
			if dramaImage(op.Object) && (!human || !imageScope(m.Category, op.Object)) {
				return preparePlan{}, ErrForbidden
			}
			if op.Object == mvAudioObject {
				if !human || op.Field != "reference" || op.Action != "edit" || op.Value == nil || !ValidID(*op.Value) ||
					m.Category != "creative_video" || string(m.Extensions[productionFormatKey]) != `"mv"` || len(m.Extensions[sourceWorkKey]) > 0 ||
					w[mvAudioObject] != nil || slices.ContainsFunc(m.DomainDocuments, func(d DomainDocument) bool { return d.Type == "project-content" }) {
					return preparePlan{}, ErrForbidden
				}
			}
			if w[op.Object] == nil {
				w[op.Object] = map[string]workField{}
			}
			if op.Field == "final" {
				prompt := w[op.Object]["prompt"]
				if !human || op.Action != "edit" || op.Value == nil || *op.Value != prompt.Version || strings.TrimSpace(prompt.Value) == "" || len(*c.Workbench) != 1 || m.Category != "script" {
					return preparePlan{}, ErrForbidden
				}
			}
			if (op.Field == "generation" || op.Field == "candidate") && (!human || op.Action != "edit") {
				return preparePlan{}, ErrForbidden
			}
			// Studio reserves "original" for media transport, including nested replies.
			if op.Field == "original" {
				return preparePlan{}, ErrForbidden
			}
			if op.Field == "imported_take" && (!original || !human || op.Action != "edit" || len(*c.Workbench) != 1 ||
				shotFrameKey(m.Category, op.Object) == "" || op.Value == nil || !ValidID(*op.Value)) {
				return preparePlan{}, ErrForbidden
			}
			field := w[op.Object][op.Field]
			// An archived preview must never follow a new set of middle shots.
			if rangeObject(m.Category, op.Object) && op.Field == "order" && field.Human && (op.Action != "edit" || op.Value == nil || *op.Value != field.Value) {
				return preparePlan{}, ErrConflict
			}
			if err = field.apply(m, op, r.CommitID, human); err != nil {
				return preparePlan{}, err
			}
			if op.Field == "imported_take" {
				prior := w[op.Object][op.Field]
				if prior.FileVersion != "" && prior.workValue != field.workValue {
					if field.OriginalHistory == nil {
						field.OriginalHistory = map[string]string{}
					}
					field.OriginalHistory[prior.Value] = prior.FileVersion
				}
				delete(field.OriginalHistory, field.Value)
			}
			if op.Field == "upload" && frameObject(op.Object) {
				field.rememberFrame(w[op.Object][op.Field].workValue)
			}
			if op.Field == "generation" && field.Value != w[op.Object][op.Field].Value {
				field.VerifiedOutputs = nil
			}
			if op.Field == "first" && op.Action != "keep" {
				if scope := firstShotScope(m.Category, op.Object); scope != "" {
					value := field.Value
					if op.Action == "suggest" {
						value = *op.Value // apply has checked that a suggestion contains a value.
					} else {
						firstByScope[scope] = false
					}
					if value != "" && value != "1" {
						return preparePlan{}, ErrInvalid
					}
				}
			}
			if op.Field == "selected" && (op.Action == "edit" || op.Action == "adopt") {
				sameObjectEdit := slices.ContainsFunc(*c.Workbench, func(other WorkbenchChange) bool {
					return other.Object == op.Object && other.Field != op.Field
				})
				if sameObjectEdit || !previewSelectable(m, w, op.Object, field) {
					return preparePlan{}, ErrConflict
				}
			}
			if m.Category == "script" && op.Action == "draft" && duplicateDraft(w, op.Object, op.Field, field.Value) {
				return preparePlan{}, errDuplicateDraft
			}
			w[op.Object][op.Field] = field
		}
		// Check the result of the complete operation. A swap is valid in either order.
		if len(firstByScope) > 0 {
			for object, row := range w {
				if row["first"].Value != "1" {
					continue
				}
				scope := firstShotScope(m.Category, object)
				if assigned, check := firstByScope[scope]; check {
					if assigned {
						return preparePlan{}, ErrConflict
					}
					firstByScope[scope] = true
				}
			}
		}
		r.Changes = &Changes{}
		plan, err := changed(m, r)
		if err != nil {
			return preparePlan{}, err
		}
		if plan.Manifest.Extensions == nil {
			plan.Manifest.Extensions = map[string]json.RawMessage{}
		}
		plan.Manifest.Extensions[workbenchKey], err = json.Marshal(w)
		if err != nil {
			return preparePlan{}, ErrInvalid
		}
		raw, err := json.Marshal(plan.Manifest)
		if err != nil || len(raw) > MaxManifestBytes {
			return preparePlan{}, ErrInvalid
		}
		return plan, nil
	}
}
