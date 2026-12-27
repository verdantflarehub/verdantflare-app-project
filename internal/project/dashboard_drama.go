package project

import (
	"context"
	"strings"
)

// The dashboard sends one text field and stable business keys. Never accept
// document paths, array indexes or client-supplied content references here.
type dramaTextEdit struct {
	Kind    string `json:"kind"`
	Episode string `json:"episode,omitempty"`
	Scene   string `json:"scene,omitempty"`
	State   string `json:"state,omitempty"`
	Mark    string `json:"mark,omitempty"`
	Key     string `json:"key"`
	Text    string `json:"text"`
}
type dramaEditRequest struct {
	ProjectID          string `json:"project_id"`
	ExpectedRevisionID string `json:"expected_revision_id"`
	CommitID           string `json:"commit_id"`
	Changes            struct {
		Text dramaTextEdit `json:"set_drama_text"`
	} `json:"changes"`
}

func uniqueDramaObject(items any, key string) contentObject {
	var match contentObject
	for _, item := range listOf(items) {
		obj := objectOf(item)
		if str(obj["key"]) == key {
			if match != nil {
				return nil
			}
			match = obj
		}
	}
	return match
}

func (edit dramaTextEdit) apply(drama contentObject) error {
	if edit.Key == "" || strings.TrimSpace(edit.Text) == "" || len(edit.Text) > 128<<10 {
		return ErrInvalid
	}
	target, field, err := edit.lookup(drama)
	if err != nil {
		return err
	}
	if target == nil || target[field] == edit.Text {
		return ErrInvalid
	}
	target[field] = edit.Text
	return nil
}

func (s *Service) dashboardDramaEdit(ctx context.Context, p Principal, request dramaEditRequest) (Result, error) {
	if !ValidID(request.ProjectID) || !ValidID(request.ExpectedRevisionID) || !ValidID(request.CommitID) {
		return Result{}, ErrInvalid
	}
	if err := writable(ctx, s.db, p, request.ProjectID); err != nil {
		return Result{}, err
	}
	doc, err := s.publicationDocument(ctx, p, request.ProjectID, request.ExpectedRevisionID)
	if err != nil {
		return Result{}, err
	}
	edit := request.Changes.Text
	if !edit.lookEdit() && (edit.Mark != "" || edit.State != "") {
		return Result{}, ErrInvalid
	}
	if request.Changes.Text.manuscript() {
		return s.editManuscript(ctx, p, request, doc)
	}
	drama := objectOf(doc.Root["ai_short_drama"])
	if edit.lookEdit() {
		err = edit.editLook(drama, request.CommitID)
	} else if request.Changes.Text.Kind == "score" {
		err = request.Changes.Text.addScore(drama, request.CommitID)
	} else {
		err = request.Changes.Text.apply(drama)
	}
	if err != nil {
		return Result{}, err
	}
	return s.commitDramaEdit(ctx, p, doc, request.CommitID, request)
}

func (s *Service) commitDramaEdit(ctx context.Context, p Principal, doc publicationDocument, commitID string, request any) (Result, error) {
	expanded, err := doc.commit(commitID)
	if err != nil {
		return Result{}, err
	}
	// Hash the small, original request so commit_status works after a lost
	// response. Only server-expanded project-content can use the larger limit.
	return s.commitPrepared(ctx, p, expanded, request, false, func(previous Manifest, r CommitRequest) (preparePlan, error) {
		if err := dashboardEditDocument(r, previous); err != nil {
			return preparePlan{}, err
		}
		plan, err := changedWithInlineLimit(previous, r, MaxManifestBytes)
		if link, ok := request.(scoreSourceRequest); ok {
			plan.ScoreProject = link.Changes.Source.ProjectID
		}
		return plan, err
	})
}

func (edit dramaTextEdit) lookup(drama contentObject) (contentObject, string, error) {
	if edit.Key == "" {
		return nil, "", ErrInvalid
	}
	var target contentObject
	field := "description"
	switch edit.Kind {
	case "shot":
		if edit.Episode == "" || edit.Scene == "" {
			return nil, "", ErrInvalid
		}
		ep := uniqueDramaObject(drama["episodes"], edit.Episode)
		scene := uniqueDramaObject(ep["scenes"], edit.Scene)
		target = uniqueDramaObject(scene["shots"], edit.Key)
		field = "overview"
	case "material", "deliverable":
		if edit.Episode != "" || edit.Scene != "" {
			return nil, "", ErrInvalid
		}
		group := "globals"
		if edit.Kind == "deliverable" {
			group = "deliverables"
		}
		target = uniqueDramaObject(drama[group], edit.Key)
	default:
		return nil, "", ErrInvalid
	}

	if target == nil {
		return nil, "", ErrInvalid
	}
	return target, field, nil
}
