package project

import (
	"context"
	"encoding/json"
	"strings"
)

// Shared images are scoped by material and state. They must also work before
// the first scene exists, independently of any shot's draft.
func defaultLookObject(key string) bool {
	return lookObject(key) && strings.Count(key, "/") == 2
}

func defaultLookVersion(g contentObject, state string) string {
	for _, value := range listOf(g["selected_versions"]) {
		sel := objectOf(value)
		if sel["state_key"] == state && sel["purpose"] == "image" {
			return str(sel["version_key"])
		}
	}
	return ""
}

func protectDefaultLook(before, after contentObject, key string, row map[string]workField) error {
	state := strings.Split(key, "/")[2]
	prev, next := lookOwner(before, key), lookOwner(after, key)
	old, current := defaultLookVersion(prev, state), defaultLookVersion(next, state)
	if row["adopted"].Human && (old == "" || old != current || prev["kind"] != next["kind"] || !contentEqual(uniqueDramaObject(prev["states"], state), uniqueDramaObject(next["states"], state))) {
		return ErrForbidden
	}
	if current != old && current != "" {
		for _, id := range outputIDs(uniqueDramaObject(next["versions"], current), "image") {
			if id == row["candidate"].Value || id == row["upload"].Value {
				return ErrForbidden
			}
		}
	}
	return nil
}

// Only the interactive operation can change the state image. The published
// document, its manifest projection and the human pin share one revision.
func (s *Service) adoptDefaultLook(ctx context.Context, p Principal, r shotLookRequest, doc publicationDocument, edit shotLook) (Result, error) {
	op := edit.Image
	if op == nil || !defaultLookObject(op.Object) || edit.Shots == nil || len(edit.Shots) != 0 || edit.Origin != nil || edit.Replaces != "" {
		return Result{}, ErrInvalid
	}
	d := objectOf(doc.Root["ai_short_drama"])
	g := lookOwner(d, op.Object)
	if g == nil || defaultLookVersion(g, edit.State) != edit.Version {
		return Result{}, ErrConflict
	}
	if err := edit.addImage(d, doc, r.CommitID); err != nil {
		return Result{}, err
	}
	selected := []any{}
	for _, value := range listOf(g["selected_versions"]) {
		sel := objectOf(value)
		if sel["state_key"] != edit.State || sel["purpose"] != "image" {
			selected = append(selected, value)
		}
	}
	g["selected_versions"] = append(selected, contentObject{"state_key": edit.State, "purpose": "image", "version_key": edit.Version})
	expanded, err := doc.commit(r.CommitID)
	if err != nil {
		return Result{}, err
	}
	purpose := "drama/globals/" + edit.Material + "/" + edit.State + "/image"
	return s.commitPrepared(ctx, p, expanded, r, false, func(old Manifest, req CommitRequest) (preparePlan, error) {
		if err := dashboardEditDocument(req, old); err != nil {
			return preparePlan{}, err
		}
		plan, err := changedWithInlineLimit(old, req, MaxManifestBytes)
		if err != nil {
			return preparePlan{}, err
		}
		m := &plan.Manifest
		selection := Selection{Purpose: purpose, FileIDs: []string{op.File}}
		replaced := false
		for i, sel := range m.Selections {
			if sel.Purpose == purpose {
				m.Selections[i] = selection
				replaced = true
				break
			}
		}
		if !replaced {
			m.Selections = append(m.Selections, selection)
		}
		w, err := readWorkbench(*m)
		if err != nil {
			return preparePlan{}, err
		}
		if w[op.Object] == nil {
			w[op.Object] = map[string]workField{}
		}
		w[op.Object]["adopted"] = workField{workValue: workValue{Value: op.File, FileVersion: op.Version}, Version: r.CommitID, Human: true}
		if m.Extensions == nil {
			m.Extensions = map[string]json.RawMessage{}
		}
		m.Extensions[workbenchKey], err = json.Marshal(w)
		return plan, err
	})
}
