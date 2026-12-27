package project

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/dlclark/regexp2"
	"github.com/jackc/pgx/v5"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"github.com/verdantflarehub/verdantflare-app-project/internal/mcprpc"
)

// Compile from the startup catalog, leaving execution schemas untouched.
func compileQuoteSchemas(tools []MCPTool) (map[string]*jsonschema.Schema, error) {
	out := map[string]*jsonschema.Schema{}
	for _, op := range tools {
		if op.Name == "project.budget" {
			continue
		}
		schema := map[string]any{}
		for k, v := range op.InputSchema {
			schema[k] = v
		}
		required := []any{}
		for _, v := range schemaRequired(schema) {
			if v == "commit_id" && op.Name != "project.commit_status" && op.Name != "project.review_status" || v == "operation_id" || v == "change_id" && op.Name != "project.lifecycle_status" {
				continue
			}
			required = append(required, v)
		}
		schema["required"] = required
		if op.Name == "project.creation_space" {
			// Clone the nested path so execution still requires the commit ID.
			props := maps.Clone(schema["properties"].(map[string]any))
			audio := maps.Clone(props["audio"].(map[string]any))
			audio["required"] = slices.DeleteFunc(slices.Clone(schemaRequired(audio)), func(k any) bool { return k == "commit_id" })
			props["audio"] = audio
			schema["properties"] = props
		}
		c := jsonschema.NewCompiler()
		c.AssertFormat()
		c.UseRegexpEngine(func(pattern string) (jsonschema.Regexp, error) {
			re, err := regexp2.Compile(pattern, regexp2.ECMAScript)
			if err != nil {
				return nil, err
			}
			re.MatchTimeout = 100 * time.Millisecond
			return schemaRegexp{re}, nil
		})
		url := "urn:project:quote:" + op.Name
		if err := c.AddResource(url, schema); err != nil {
			return nil, err
		}
		compiled, err := c.Compile(url)
		if err != nil {
			return nil, err
		}
		out[op.Name] = compiled
	}
	return out, nil
}
func schemaRequired(schema map[string]any) []any { keys, _ := schema["required"].([]any); return keys }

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
func quoteFailure(w http.ResponseWriter, r mcprpc.Request, status int, code, field string) {
	detail := map[string]any{"code": code, "field": field}
	if code == "unsupported_parameter" {
		detail["message"] = "Update the client, remove the unsupported parameter and query project.budget for an estimate."
	}
	writeQuote(w, r, status, detail)
}
func writeQuote(w http.ResponseWriter, r mcprpc.Request, status int, v map[string]any) {
	b, _ := json.Marshal(v)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	mcprpc.Result(w, r, map[string]any{"structuredContent": v, "content": []map[string]string{{"type": "text", "text": string(b)}}, "isError": status >= 400})
}
func (s *Service) quoteProject(w http.ResponseWriter, r *http.Request, p Principal, req mcprpc.Request, schemas map[string]*jsonschema.Schema, envelope map[string]any) {
	invalid := func(path string) { quoteFailure(w, req, 400, "INVALID_ARGUMENT", path) }
	name, _ := envelope["tool"].(string)
	if name == "" {
		invalid("tool")
		return
	}
	schema := schemas[name]
	if schema == nil {
		quoteFailure(w, req, 404, "tool_not_found", "tool")
		return
	}
	a, _ := envelope["arguments"].(map[string]any)
	if a == nil || len(envelope) != 2 {
		invalid("arguments")
		return
	}
	if k := budgetControl(a); k != "" {
		quoteFailure(w, req, 400, "unsupported_parameter", "arguments."+k)
		return
	}
	if err := schema.Validate(a); err != nil {
		path := "arguments"
		if v, ok := err.(*jsonschema.ValidationError); ok {
			for len(v.Causes) > 0 {
				v = v.Causes[0]
			}
			for _, key := range v.InstanceLocation {
				path += "." + key
			}
			if req, ok := v.ErrorKind.(*kind.Required); ok && len(req.Missing) > 0 {
				path += "." + req.Missing[0]
			}
		}
		invalid(path)
		return
	}
	id, _ := a["project_id"].(string)
	if locator, ok := a["target_locator"].(map[string]any); ok {
		id, _ = locator["project_id"].(string)
	}
	if hdr := r.Header.Get("X-Project-Id"); hdr != "" && hdr != id {
		invalid("arguments.project_id")
		return
	}
	if err := s.quoteAccess(r, p, name, id, a); err != nil {
		status, code := httpFailure(err)
		quoteFailure(w, req, status, code, "arguments")
		return
	}
	writeQuote(w, req, 200, projectQuote(name, a))
}
func projectQuote(name string, a map[string]any) map[string]any {
	basis := map[string]any{"count": 1, "operation": strings.TrimPrefix(name, "project.")}
	for _, k := range []string{"source_file_ids", "changes"} {
		if v, ok := a[k].([]any); ok {
			basis[k+"_count"] = len(v)
		}
	}
	if name == "project.creation_space" {
		basis["action"] = a["action"]
		if audio, ok := a["audio"].(map[string]any); ok {
			basis["kind"] = audio["kind"]
		}
	}
	if name == "project.open" {
		write, _ := a["require_write"].(bool)
		basis["require_write"] = write
	}
	if edge, ok := a["edge"]; ok {
		basis["edge"] = edge
	}
	q := map[string]any{"tool": name, "estimated_at": time.Now().UTC().Format(time.RFC3339Nano), "basis": basis, "status": "free", "items": []any{}, "reason": nil, "points": nil}
	if name == "project.drama_rewrite" {
		q["status"] = "unknown"
		q["items"] = []any{map[string]any{"source": "text_model", "unit": nil, "amount": nil}}
		q["reason"] = "Model usage and native rates are unavailable before rewriting."
	}
	return q
}
func (s *Service) quoteAccess(r *http.Request, p Principal, name, id string, a map[string]any) error {
	ctx := r.Context()
	switch name {
	case "project.create":
		if group, ok := a["group_id"].(string); ok {
			if !ValidID(group) {
				return ErrInvalid
			}
			if s.db == nil {
				return ErrDependency
			}
			var allowed bool
			err := s.db.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM studio.project_groups WHERE organization_id=$1 AND group_id=$2 AND members->>$3::text='creator')", p.OrganizationID, group, p.SubjectID).Scan(&allowed)
			if err != nil {
				return err
			}
			if !allowed {
				return ErrForbidden
			}
		} else if !allowPersonalCreation(true, r.Header) {
			return ErrForbidden
		}
		return nil
	case "project.creation_space":
		return s.quoteCreationSpace(ctx, p, a)
	case "project.list":
		return nil
	}
	if !ValidID(id) {
		return ErrInvalid
	}
	if s.db == nil {
		return ErrDependency
	}
	switch name {
	case "project.open":
		// Check membership and the selected revision in one snapshot, without
		// loading a manifest or populating the Artifact cache.
		revision, _ := a["revision_id"].(string)
		write, _ := a["require_write"].(bool)
		var member string
		var ready, exists bool
		err := s.db.QueryRow(ctx, `SELECT m.role,p.head_revision_id IS NOT NULL,r.revision_id IS NOT NULL
 FROM studio.projects p JOIN studio.project_members m USING(organization_id,project_id)
 LEFT JOIN studio.project_revisions r ON r.organization_id=p.organization_id AND r.project_id=p.project_id
 AND r.revision_id=COALESCE(NULLIF($4::text,'')::uuid,p.head_revision_id)
 WHERE p.organization_id=$1 AND p.project_id=$2 AND m.subject_id=$3 AND NOT p.deleted`, p.OrganizationID, id, p.SubjectID, revision).Scan(&member, &ready, &exists)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrForbidden
		}
		if err != nil {
			return err
		}
		if write && member != "owner" && member != "editor" {
			return ErrForbidden
		}
		if !ready {
			return ErrNotReady
		}
		if !exists {
			return ErrNotFound
		}
		return nil
	case "project.delete", "project.restore", "project.lifecycle_status":
		if allowPersonalCreation(true, r.Header) {
			ctx = withLifecycleAdmin(ctx, p)
		}
		return authorizeLifecycle(ctx, s.db, p, id, false)
	case "project.drama_rewrite":
		if s.rewriter == nil || s.rewriter.org != p.OrganizationID {
			return ErrNotReady
		}
		return writable(ctx, s.db, p, id)
	case "project.character_import":
		if err := writable(ctx, s.db, p, id); err != nil {
			return err
		}
		source, _ := a["source_project_id"].(string)
		_, err := role(ctx, s.db, p, source)
		return err
	case "project.crew_task":
		member, err := role(ctx, s.db, p, id)
		if err != nil {
			return err
		}
		action, _ := a["action"].(string)
		worker := action == "claim" || action == "submit" || action == "pause" || action == "status" && !crewDirector(member)
		lease, _ := a["lease_token"].(string)
		if !worker {
			if !crewDirector(member) || action == "revise" {
				return ErrForbidden
			}
			if lease != "" {
				return ErrInvalid
			}
			return nil
		}
		if member != "reader" {
			return ErrForbidden
		}
		var st CrewState
		err = s.db.QueryRow(ctx, "SELECT state FROM studio.project_crew_tasks WHERE organization_id=$1 AND project_id=$2 AND task_id=$3", p.OrganizationID, id, a["task_id"]).Scan(&st)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrForbidden
		}
		if err != nil {
			return err
		}
		if st.Assignment.Worker != p.SubjectID || !crewLeaseValid(lease, st.Assignment.LeaseSHA) {
			return ErrForbidden
		}
		return nil
	case "project.crew_task_list", "project.crew_task_opinions", "project.commit", "project.use_asset", "project.review_append", "project.production_apply":
		return writable(ctx, s.db, p, id)
	}
	_, err := role(ctx, s.db, p, id)
	return err
}

func (s *Service) quoteCreationSpace(ctx context.Context, p Principal, a map[string]any) error {
	if s.db == nil {
		return ErrDependency
	}
	space, err := findCreationSpace(ctx, s.db, p)
	if err != nil {
		return err
	}
	switch a["action"] {
	case "lookup":
		return nil
	case "ensure":
		if space.project == "" && !s.creationEnabled {
			return ErrNotReady
		}
		return nil
	case "register_audio":
		if !s.creationEnabled || !space.ready {
			return ErrNotReady
		}
	default:
		return ErrInvalid
	}
	var in personalAudioInput
	raw, err := json.Marshal(a["audio"])
	if err != nil || json.Unmarshal(raw, &in) != nil {
		return ErrInvalid
	}
	if _, ok := in.validate(true); !ok {
		return ErrInvalid
	}
	var current bool
	err = s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM studio.projects
        WHERE organization_id=$1 AND project_id=$2 AND owner_id=$3 AND creation_space
        AND NOT deleted AND head_revision_id=$4)`, p.OrganizationID, space.project, p.SubjectID, in.Revision).Scan(&current)
	if err != nil {
		return err
	}
	if !current {
		return ErrConflict
	}
	checker, ok := s.content.(interface {
		QuotePersonalAudio(context.Context, Principal, string, string, string) error
	})
	if !ok {
		return ErrDependency
	}
	return checker.QuotePersonalAudio(ctx, p, space.project, in.MediaID, in.SHA)
}

// budgetSource reads only the saved revision projection. Opening the manifest
// through Artifact would populate caches and add a version.read event.
type budgetSourceRequest struct {
	ProjectID    string `json:"project_id"`
	RevisionID   string `json:"revision_id"`
	RequireWrite bool   `json:"require_write"`
	ArtifactID   string `json:"artifact_id,omitempty"`
}

func (s *Service) budgetSource(r *http.Request, p Principal, in budgetSourceRequest) (any, error) {
	if !ValidID(in.ProjectID) || !ValidID(in.RevisionID) || in.ArtifactID != "" && (!strings.HasPrefix(in.ArtifactID, "vfa1_") || !ValidID(in.ArtifactID[5:])) {
		return nil, ErrInvalid
	}
	if hdr := r.Header.Get("X-Project-Id"); hdr != "" && hdr != in.ProjectID {
		return nil, ErrInvalid
	}
	if s.db == nil {
		return nil, ErrDependency
	}
	var member string
	var raw []byte
	err := s.db.QueryRow(r.Context(), `SELECT m.role,r.manifest_json
 FROM studio.projects p JOIN studio.project_members m USING(organization_id,project_id)
 LEFT JOIN studio.project_revisions r ON r.organization_id=p.organization_id AND r.project_id=p.project_id AND r.revision_id=$4
 WHERE p.organization_id=$1 AND p.project_id=$2 AND m.subject_id=$3 AND NOT p.deleted AND p.head_revision_id IS NOT NULL`,
		p.OrganizationID, in.ProjectID, p.SubjectID, in.RevisionID).Scan(&member, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrForbidden
	}
	if err != nil {
		return nil, err
	}
	write := member == "owner" || member == "editor"
	if in.RequireWrite && !write {
		return nil, ErrForbidden
	}
	if len(raw) == 0 {
		return nil, ErrNotFound
	}
	var manifest Manifest
	if json.Unmarshal(raw, &manifest) != nil || manifest.ProjectID != in.ProjectID {
		return nil, ErrNotReady
	}
	files := []map[string]ContentRef{}
	if in.ArtifactID != "" {
		var found ContentRef
		for _, file := range manifest.Files {
			ref := file.Content
			if "vfa1_"+ref.VersionID != in.ArtifactID {
				continue
			}
			if !ref.Valid() || found.Valid() && found != ref {
				return nil, ErrNotFound
			}
			found = ref
		}
		if !found.Valid() {
			return nil, ErrNotFound
		}
		files = append(files, map[string]ContentRef{"content_ref": found})
	}
	return map[string]any{"project_id": in.ProjectID, "revision_id": in.RevisionID, "can_write": write, "manifest": map[string]any{"files": files}}, nil
}
