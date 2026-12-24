package project

import (
	"context"
	"regexp"
	"strings"
)

// This service receipt is never a client-supplied manifest. Existing productions
// must use their own collection workflow, including their approval checks.
type videoCandidate struct {
	Project   string     `json:"project_id"`
	Expected  string     `json:"expected_revision_id"`
	Operation string     `json:"operation_id"`
	Task      string     `json:"task_id"`
	Direction string     `json:"direction"`
	Frames    int        `json:"frames"`
	Media     ContentRef `json:"media"`
	Hash      string     `json:"sha256"`
}

var candidateTaskID = regexp.MustCompile(`^vec-[0-9]{14}-[0-9]{4,16}$`)

func (c videoCandidate) checkVersion(p Principal, v ContentVersion) error {
	if v.ContentRef != c.Media || v.OrganizationID != p.OrganizationID || v.CreatedBy != p.SubjectID ||
		v.Source.Kind != "task_output" || v.Source.ServiceID != "video" || v.Source.ProjectID != c.Project ||
		v.Source.RunID != c.Task || v.MIME != "video/mp4" || v.SHA256 != c.Hash || v.Size <= 0 {
		return ErrForbidden
	}
	return nil
}

func (s *Service) collectVideoCandidate(ctx context.Context, p Principal, c videoCandidate) (Result, error) {
	if !ValidID(c.Project) || !ValidID(c.Expected) || !ValidID(c.Operation) || !candidateTaskID.MatchString(c.Task) ||
		!c.Media.Valid() || !filmSHA.MatchString(c.Hash) || c.Frames < 1 || c.Frames > 24*60 {
		return Result{}, ErrInvalid
	}
	if err := writable(ctx, s.db, p, c.Project); err != nil {
		return Result{}, err
	}
	v, err := s.content.Metadata(ctx, p, c.Media, Access{})
	if err != nil {
		return Result{}, err
	}
	if err = c.checkVersion(p, v); err != nil {
		return Result{}, err
	}
	req := CommitRequest{ProjectID: c.Project, ExpectedRevisionID: c.Expected, CommitID: c.Operation, Changes: &Changes{}}
	return s.commitPrepared(ctx, p, req, c, false, c.plan)
}

func (c videoCandidate) plan(m Manifest, req CommitRequest) (preparePlan, error) {
	if m.Category != "creative_video" || m.ProjectID != c.Project || len(m.DomainDocuments) != 0 || len(m.Selections) != 0 {
		return preparePlan{}, ErrConflict
	}
	for _, f := range m.Files {
		path := strings.ToLower(f.Path)
		if f.Role == "video" || f.Role == "output" || strings.HasPrefix(path, "production/") ||
			strings.HasSuffix(path, ".mp4") || strings.HasSuffix(path, ".webm") || strings.HasSuffix(path, ".mov") ||
			strings.HasSuffix(path, "project-content.json") || f.Content == c.Media {
			return preparePlan{}, ErrConflict
		}
	}
	run := RunRef{ServiceID: "video", RunID: c.Task}
	linked := false
	for _, r := range m.RunRefs {
		switch r.ServiceID {
		case "video", "video-mcp", "video-engine-cluster":
			if r.RunID != c.Task || linked {
				return preparePlan{}, ErrConflict
			}
			linked = true
			run = r
		}
	}
	path := "Candidates/" + c.Task + ".mp4"
	updates := []FileUpdate{{Path: path, Role: "video", Content: &c.Media}}
	req.Changes = &Changes{UpsertFiles: &updates}
	plan, err := changed(m, req)
	if err != nil {
		return preparePlan{}, err
	}
	if !linked {
		plan.Manifest.RunRefs = append(plan.Manifest.RunRefs, run)
	}
	var fileID string
	for _, file := range plan.Manifest.Files {
		if file.Path == path {
			fileID = file.ID
		}
	}
	if !ValidID(fileID) {
		return preparePlan{}, ErrInvalid
	}
	doc := newFilmDocument(filmState{Shot: filmShot{ShotID: "S01", Intent: m.Name}}, m)
	work := objectOf(doc["creative_video"])
	work["direction"] = c.Direction
	shot := objectOf(listOf(work["shots"])[0])
	shot["planned_frames"] = c.Frames
	shot["take_keys"] = []any{c.Task}
	work["takes"] = []any{contentObject{"key": c.Task, "shot_key": "S01", "file_id": fileID, "status": "candidate",
		"run_ref": contentObject{"service_id": run.ServiceID, "run_id": run.RunID}, "input_file_ids": []any{}}}
	docID := newID()
	plan.Manifest.Files = append(plan.Manifest.Files, File{ID: docID, Path: "Candidates/project-content.json", Role: "document"})
	plan.Manifest.DomainDocuments = []DomainDocument{{Type: "project-content", FileID: docID}}
	data := filmJSON(doc)
	if _, err = creativeShape([]byte(data), plan.Manifest); err != nil {
		return preparePlan{}, err
	}
	plan.Writes = append(plan.Writes, TextWrite{WriteID: newID(), FileID: docID, Text: data, MIME: "application/json"})
	return plan, nil
}
