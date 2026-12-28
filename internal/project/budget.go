package project

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/verdantflarehub/verdantflare-app-project/internal/mcprpc"
)

func budgetControl(a map[string]any) string {
	for k := range a {
		switch strings.ToLower(strings.ReplaceAll(k, "_", "")) {
		case "budget", "budgetlimit", "budgetunit", "budgetpercall", "totalbudget", "priceceiling", "maxcost", "maxprice", "costlimit", "points", "platformpoints", "quoteid",
			"approval", "approved", "approvalid", "budgetapproved":
			return k
		}
	}
	return ""
}
func parameterFailure(w http.ResponseWriter, r mcprpc.Request, status int, code, field string) {
	detail := map[string]any{"code": code, "field": field}
	if code == "unsupported_parameter" {
		detail["message"] = "Remove the unsupported parameter and retry."
	}
	writeParameterError(w, r, status, detail)
}
func writeParameterError(w http.ResponseWriter, r mcprpc.Request, status int, v map[string]any) {
	b, _ := json.Marshal(v)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	mcprpc.Result(w, r, map[string]any{"structuredContent": v, "content": []map[string]string{{"type": "text", "text": string(b)}}, "isError": status >= 400})
}

// Preserve the internal preflight receipt for existing callers.
func accessReceipt(write bool) map[string]any {
	basis := map[string]any{"operation": "open", "count": 1, "require_write": write}
	return map[string]any{"tool": "project.open", "estimated_at": time.Now().UTC().Format(time.RFC3339Nano), "basis": basis, "status": "free", "items": []any{}, "reason": nil, "points": nil}
}
func (s *Service) checkProjectAccess(ctx context.Context, p Principal, req OpenRequest) error {
	id := req.ProjectID
	if !ValidID(id) {
		return ErrInvalid
	}
	_, err := s.readRevision(ctx, p, req)
	return err
}

// budgetSource reads only the saved revision projection. Opening the manifest
// through Artifact would populate caches and add a version.read event.
type budgetSourceRequest struct {
	ProjectID    string `json:"project_id"`
	RevisionID   string `json:"revision_id"`
	RequireWrite bool   `json:"require_write"`
	ArtifactID   string `json:"artifact_id,omitempty"`
}

func (s *Service) budgetProjection(r *http.Request, p Principal, in budgetSourceRequest) (*Manifest, bool, error) {
	if !ValidID(in.ProjectID) || !ValidID(in.RevisionID) || in.ArtifactID != "" && (!strings.HasPrefix(in.ArtifactID, "vfa1_") || !ValidID(in.ArtifactID[5:])) {
		return nil, false, ErrInvalid
	}
	if hdr := r.Header.Get("X-Project-Id"); hdr != "" && hdr != in.ProjectID {
		return nil, false, ErrInvalid
	}
	if s.db == nil {
		return nil, false, ErrDependency
	}
	var member string
	var raw []byte
	err := s.db.QueryRow(r.Context(), `SELECT m.role,r.manifest_json
 FROM studio.projects p JOIN studio.project_members m USING(organization_id,project_id)
 LEFT JOIN studio.project_revisions r ON r.organization_id=p.organization_id AND r.project_id=p.project_id AND r.revision_id=$4
 WHERE p.organization_id=$1 AND p.project_id=$2 AND m.subject_id=$3 AND NOT p.deleted AND p.head_revision_id IS NOT NULL`,
		p.OrganizationID, in.ProjectID, p.SubjectID, in.RevisionID).Scan(&member, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, ErrForbidden
	}
	if err != nil {
		return nil, false, err
	}
	write := member == "owner" || member == "editor"
	if in.RequireWrite && !write {
		return nil, false, ErrForbidden
	}
	if len(raw) == 0 {
		return nil, false, ErrNotFound
	}
	var manifest Manifest
	if json.Unmarshal(raw, &manifest) != nil || manifest.ProjectID != in.ProjectID {
		return nil, false, ErrNotReady
	}
	return &manifest, write, nil
}

func (m *Manifest) fixedBudgetFile(id string) (ContentRef, error) {
	var found ContentRef
	for _, file := range m.Files {
		ref := file.Content
		if "vfa1_"+ref.VersionID != id {
			continue
		}
		if !ref.Valid() || found.Valid() && found != ref {
			return ContentRef{}, ErrNotFound
		}
		found = ref
	}
	if !found.Valid() {
		return ContentRef{}, ErrNotFound
	}
	return found, nil
}

func (s *Service) budgetSource(r *http.Request, p Principal, in budgetSourceRequest) (any, error) {
	manifest, write, err := s.budgetProjection(r, p, in)
	if err != nil {
		return nil, err
	}
	files := []map[string]ContentRef{}
	if in.ArtifactID != "" {
		found, err := manifest.fixedBudgetFile(in.ArtifactID)
		if err != nil {
			return nil, err
		}
		files = append(files, map[string]ContentRef{"content_ref": found})
	}
	return map[string]any{"project_id": in.ProjectID, "revision_id": in.RevisionID, "can_write": write, "manifest": map[string]any{"files": files}}, nil
}

type speechInputs struct {
	VoiceProfile      string            `json:"voice_profile,omitempty"`
	WorldVoice        *speechWorldVoice `json:"world_voice,omitempty"`
	ScriptRef         string            `json:"script_ref,omitempty"`
	LexiconRef        string            `json:"lexicon_ref,omitempty"`
	EmotionArtifactID string            `json:"emotion_artifact_id,omitempty"`
}
type speechWorldVoice struct {
	AssetID   string `json:"asset_id"`
	VersionID string `json:"asset_version_id"`
}

type budgetAccessRequest struct {
	OpenRequest
	SpeechInputs *speechInputs `json:"speech_inputs,omitempty"`
}

// Only the restricted read listener may verify a fixed speech selection.
// Keep ordinary access receipts and the project/open request unchanged.
type readListenerKey struct{}

func (s *Service) speechAccess(r *http.Request, p Principal, req budgetAccessRequest) (any, error) {
	in := req.SpeechInputs
	if !req.RequireWrite || !ValidID(req.RevisionID) || (in.VoiceProfile == "") == (in.WorldVoice == nil) {
		return nil, ErrInvalid
	}
	if v := in.WorldVoice; v != nil && (!ValidID(v.AssetID) || !ValidID(v.VersionID)) {
		return nil, ErrInvalid
	}
	ids := []string{in.VoiceProfile, in.ScriptRef, in.LexiconRef, in.EmotionArtifactID}
	for _, id := range ids {
		if id != "" && (!strings.HasPrefix(id, "vfa1_") || !ValidID(id[5:])) {
			return nil, ErrInvalid
		}
	}
	m, _, err := s.budgetProjection(r, p, budgetSourceRequest{ProjectID: req.ProjectID, RevisionID: req.RevisionID, RequireWrite: true})
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if id != "" {
			if _, err := m.fixedBudgetFile(id); err != nil {
				return nil, err
			}
		}
	}
	if v := in.WorldVoice; v != nil {
		found := false
		for _, ref := range m.AssetRefs {
			if ref.AssetID == v.AssetID && ref.VersionID == v.VersionID {
				found = true
				break
			}
		}
		if !found {
			return nil, ErrNotFound
		}
	}
	receipt := accessReceipt(true)
	receipt["basis"].(map[string]any)["speech_inputs_checked"] = true
	return receipt, nil
}
