package project

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/verdantflarehub/verdantflare-app-project/internal/strictjson"
)

type OpenRequest struct {
	ShotObject   string `json:"shot_object,omitempty"`
	ProjectID    string `json:"project_id"`
	RevisionID   string `json:"revision_id,omitempty"`
	RequireWrite bool   `json:"require_write,omitempty"`
}
type StatusRequest struct {
	ProjectID string `json:"project_id"`
	CommitID  string `json:"commit_id"`
}

// ReadHandler limits the independently authenticated peer listener to project reads and access probes.
func ReadHandler(read, health http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawPath == "" && r.URL.RawQuery == "" && !r.URL.ForceQuery {
			switch {
			case r.Method == http.MethodPost && (r.URL.Path == "/internal/v1/project/open" || r.URL.Path == "/internal/v1/project/budget_access"):
				read.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), readListenerKey{}, true)))
				return
			case r.Method == http.MethodGet && r.URL.Path == "/health":
				health.ServeHTTP(w, r)
				return
			}
		}
		http.NotFound(w, r)
	})
}

// HTTPHandler exposes only the internal service protocol, not a public identity
// boundary. The Gateway must supply principals from a verified session.
func (s *Service) HTTPHandler(serviceToken string, _ ...string) (http.Handler, error) {
	return s.HTTPHandlerWithCallers(serviceToken, nil)
}

func allowPersonalCreation(primary bool, headers http.Header) bool {
	values := headers.Values("X-VF-Group-Admin")
	return primary && len(values) == 1 && values[0] == "1"
}

func (s *Service) HTTPHandlerWithCallers(serviceToken string, callers []ScopedCaller) (http.Handler, error) {
	if len(serviceToken) < 32 || strings.ContainsAny(serviceToken, " \r\n\t") {
		return nil, ErrInvalid
	}
	compiledCallers, err := compileScopedCallers(serviceToken, callers)
	if err != nil {
		return nil, err
	}
	expected := sha256.Sum256([]byte("Bearer " + serviceToken))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		p := Principal{OrganizationID: r.Header.Get("X-Organization-Id"), SubjectID: r.Header.Get("X-User-Id"), RequestID: r.Header.Get("X-Request-Id")}
		var diag createDiagnostic
		reject := func(reason string, cause error) {
			if r.URL.Path == "/internal/v1/project/create" {
				if !ValidID(p.RequestID) {
					p.RequestID = newID()
				}
				status, _ := httpFailure(cause)
				diag.reason = reason
				diag.log(r.Context(), p, status)
			}
			httpError(w, p, cause)
		}
		authHeader := r.Header.Get("Authorization")
		actual := sha256.Sum256([]byte(authHeader))
		for _, header := range []string{"Authorization", "X-Organization-Id", "X-User-Id", "X-Request-Id"} {
			if len(r.Header.Values(header)) != 1 {
				reject("principal_headers", ErrForbidden)
				return
			}
		}
		primaryOK := subtle.ConstantTimeCompare(actual[:], expected[:]) == 1
		if !primaryOK {
			matched, routeAllowed := matchScopedCaller(authHeader, r.Method, r.URL.Path, compiledCallers, time.Now().UTC())
			if !matched || !routeAllowed {
				reject("caller_denied", ErrForbidden)
				return
			}
		}
		if !p.Valid() {
			reject("invalid_principal", ErrForbidden)
			return
		}
		origins := r.Header.Values("X-Review-Origin")
		if len(origins) > 1 || len(origins) == 1 && origins[0] != "agent" && origins[0] != "human_interactive" {
			reject("invalid_review_origin", ErrForbidden)
			return
		}
		p.ReviewOrigin = "agent"
		if len(origins) == 1 {
			p.ReviewOrigin = origins[0]
		}
		switch r.URL.Path {
		case "/internal/v1/project/list", "/internal/v1/project/open", "/internal/v1/project/delete", "/internal/v1/project/restore", "/internal/v1/project/lifecycle_status":
			if allowPersonalCreation(primaryOK, r.Header) {
				r = r.WithContext(withLifecycleAdmin(r.Context(), p))
			}
		}
		mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if r.Method != "POST" || r.URL.RawQuery != "" || err != nil || mt != "application/json" || r.Header.Get("Content-Encoding") != "" {
			reject("invalid_transport", ErrInvalid)
			return
		}
		data, err := io.ReadAll(io.LimitReader(r.Body, MaxManifestBytes+1))
		if err != nil || len(data) > MaxManifestBytes {
			reject("invalid_body", ErrInvalid)
			return
		}
		decode := func(v any) bool {
			if strictjson.Decode(bytes.NewReader(data), MaxManifestBytes, v) != nil {
				if r.URL.Path == "/internal/v1/project/create" {
					diag.invalidArguments(data)
				}
				reject(diag.reason, ErrInvalid)
				return false
			}
			return true
		}
		var result any
		switch r.URL.Path {
		case tryonPhotoPath:
			var req struct {
				ProjectID string `json:"project_id"`
			}
			if !decode(&req) {
				return
			}
			err = s.authorizeTryOnPhoto(r.Context(), p, req.ProjectID)
			result = map[string]bool{"allowed": err == nil}
		case "/internal/v1/project/skill_guide":
			var q filmQuery
			if !decode(&q) {
				return
			}
			result, err = s.filmGuide(r.Context(), p, q, serviceToken)
		case "/internal/v1/project/production_read":
			var q filmRead
			if !decode(&q) {
				return
			}
			result, err = s.loadProduction(r.Context(), p, q.Project, true)
		case "/internal/v1/project/production_apply":
			var q filmApply
			if !decode(&q) {
				return
			}
			result, err = filmOperation(s, r.Context(), p, q, serviceToken)
		case "/internal/v1/project/production_resolve":
			if !primaryOK {
				reject("identity", ErrForbidden)
				return
			}
			var q filmResolve
			if !decode(&q) {
				return
			}
			result, err = s.resolveFilm(r.Context(), p, q)
		case "/internal/v1/project/video_candidate":
			if !primaryOK {
				reject("identity", ErrForbidden)
				return
			}
			var q videoCandidate
			if !decode(&q) {
				return
			}
			result, err = s.collectVideoCandidate(r.Context(), p, q)
		case "/internal/v1/project/production_event":
			if !primaryOK {
				reject("identity", ErrForbidden)
				return
			}
			var q filmEvent
			if !decode(&q) {
				return
			}
			result, err = s.filmReport(r.Context(), p, q)
		case "/internal/v1/project/collaboration":
			var req GroupRequest
			if !decode(&req) {
				return
			}
			groups := r.Header.Values("X-VF-Group-Admin")
			result, err = s.Collaboration(r.Context(), p, primaryOK && len(groups) == 1 && groups[0] == "1", req)
		case "/internal/v1/project/crew_task_opinions":
			var req CrewTaskOpinionsRequest
			if !decode(&req) {
				return
			}
			result, err = s.CrewTaskOpinions(r.Context(), p, req)
		case "/internal/v1/project/director_trace_list":
			var req TraceQuery
			if !decode(&req) {
				return
			}
			result, err = s.DirectorTraces(r.Context(), p, req)
		case "/internal/v1/project/crew_task_list":
			var req CrewTaskListRequest
			if !decode(&req) {
				return
			}
			result, err = s.CrewTaskList(r.Context(), p, req)
		case "/internal/v1/project/dashboard_decision":
			var req CrewRequest
			if !decode(&req) {
				return
			}
			if !req.dashboardDecision(p) {
				err = ErrForbidden
				break
			}
			result, err = s.CrewTask(r.Context(), p, req)
		case "/internal/v1/project/crew_task":
			var req CrewRequest
			if !decode(&req) {
				return
			}
			result, err = s.CrewTask(r.Context(), p, req)
		case "/internal/v1/project/review/open":
			var req ReviewOpenRequest
			if err = decodeReview(data, &req); err == nil {
				result, err = s.ReviewOpen(r.Context(), p, req)
			}
		case "/internal/v1/project/review/append":
			var req ReviewAppendRequest
			if err = decodeReview(data, &req); err == nil {
				result, err = s.ReviewAppend(r.Context(), p, req)
			}
		case "/internal/v1/project/review/status":
			var req StatusRequest
			if err = decodeReview(data, &req); err == nil {
				result, err = s.ReviewStatus(r.Context(), p, req)
			}
		case "/internal/v1/project/publication_prepare":
			var req PublicationPrepareRequest
			if !decode(&req) {
				return
			}
			result, err = s.PublicationPrepare(r.Context(), p, req)
		case "/internal/v1/project/publication_associate":
			var req PublicationAssociateRequest
			if !decode(&req) {
				return
			}
			result, err = s.PublicationAssociate(r.Context(), p, req)
		case "/internal/v1/project/publication_receipt":
			var req PublicationReceiptRequest
			if !decode(&req) {
				return
			}
			result, err = s.PublicationReceipt(r.Context(), p, req)
		case "/internal/v1/project/member_change":
			var req MemberChangeRequest
			if !decode(&req) {
				return
			}
			result, err = s.ChangeMember(r.Context(), p, req)
		case "/internal/v1/project/authorize_content":
			var req Permission
			if !decode(&req) {
				return
			}
			// This peer endpoint validates only a precise, published Project read.
			if req.Action != "read" || req.Access == nil || !ValidID(req.Access.ProjectID) || !ValidID(req.Access.RevisionID) {
				err = ErrForbidden
			} else {
				err = s.AuthorizeArtifact(r.Context(), p, req)
			}
			result = map[string]bool{"allowed": err == nil}
		case "/internal/v1/project/delete", "/internal/v1/project/restore":
			var req LifecycleRequest
			if !decode(&req) {
				return
			}
			result, err = s.ChangeLifecycle(r.Context(), p, req, r.URL.Path == "/internal/v1/project/delete")
		case "/internal/v1/project/lifecycle_status":
			var req LifecycleStatusRequest
			if !decode(&req) {
				return
			}
			result, err = s.LifecycleStatus(r.Context(), p, req)
		case "/internal/v1/project/creation_space":
			if !primaryOK || len(r.Header.Values("X-Project-Id")) != 0 {
				reject("invalid_space_context", ErrForbidden)
				return
			}
			var req creationSpaceRequest
			if !decode(&req) {
				return
			}
			result, err = s.creationSpace(r.Context(), p, req)
		case "/internal/v1/project/create":
			var req CreateRequest
			if !decode(&req) {
				return
			}
			diag.groupID = req.GroupID
			if req.GroupID == "" && !allowPersonalCreation(primaryOK, r.Header) {
				diag.reason = "personal_not_allowed"
				err = ErrForbidden
				break
			}
			result, err = s.create(r.Context(), p, req, &diag)
		case "/internal/v1/project/list":
			var req ListRequest
			if !decode(&req) {
				return
			}
			var list ListResult
			list, err = s.List(r.Context(), p, req)
			if err == nil && list.CreationGroups != nil {
				personal := allowPersonalCreation(primaryOK, r.Header)
				list.CanCreatePersonal = &personal
			}
			result = list
		case "/internal/v1/project/budget_access":
			var req budgetAccessRequest
			if !decode(&req) {
				return
			}
			if hdr := r.Header.Get("X-Project-Id"); hdr != "" && hdr != req.ProjectID || req.RevisionID != "" && !ValidID(req.RevisionID) {
				err = ErrInvalid
				break
			}
			if req.SpeechInputs != nil {
				if !primaryOK || r.Context().Value(readListenerKey{}) != true {
					err = ErrForbidden
					break
				}
				result, err = s.speechAccess(r, p, req)
				break
			}
			err = s.checkProjectAccess(r.Context(), p, req.OpenRequest)
			if err == nil {
				result = accessReceipt(req.RequireWrite)
			}
		case "/internal/v1/project/budget_source":
			var req budgetSourceRequest
			if !decode(&req) {
				return
			}
			result, err = s.budgetSource(r, p, req)
		case "/internal/v1/project/open":
			var req OpenRequest
			if !decode(&req) {
				return
			}
			if req.RequireWrite {
				err = writable(r.Context(), s.db, p, req.ProjectID)
			}
			if err == nil {
				var opened OpenResult
				opened, err = s.Open(r.Context(), p, req.ProjectID, req.RevisionID)
				if err == nil && req.ShotObject != "" && opened.CanWrite && opened.RevisionID == opened.HeadRevisionID && opened.ProductionPhase == "" {
					if rangeObject(opened.Manifest.Category, req.ShotObject) {
						opened.IndependentRange, err = s.independentRange(r.Context(), s.db, p, opened.Manifest, opened.RevisionID, req.ShotObject)
					} else if shotFrameKey(opened.Manifest.Category, req.ShotObject) == "" {
						err = ErrInvalid
					} else {
						var version string
						version, err = s.independentShot(r.Context(), s.db, p, opened.Manifest, opened.RevisionID, req.ShotObject)
						if version != "" {
							opened.IndependentShots = map[string]string{req.ShotObject: version}
						}
					}
				}
				result = opened
			}
			if err == nil && req.RequireWrite {
				err = writable(r.Context(), s.db, p, req.ProjectID)
			}
		case "/internal/v1/project/commit":
			var req CommitRequest
			req, err = decodeCommit(data)
			if err == nil {
				result, err = s.Commit(r.Context(), p, req)
			}
		case "/internal/v1/project/delivery_import":
			var req deliveryImport
			if !decode(&req) {
				return
			}
			result, err = s.importDelivery(r.Context(), p, req)
		case "/internal/v1/project/shot_input":
			var req shotInput
			if !decode(&req) {
				return
			}
			result, err = s.inspectShot(r.Context(), p, req)
		case "/internal/v1/project/run_status":
			var req struct {
				Project  string `json:"project_id"`
				Revision string `json:"revision_id"`
				Offset   int    `json:"offset"`
			}
			if !decode(&req) {
				return
			}
			if !ValidID(req.Project) || !ValidID(req.Revision) || req.Offset < 0 {
				err = ErrInvalid
				break
			}
			var opened OpenResult
			opened, err = s.Open(r.Context(), p, req.Project, req.Revision)
			if err != nil {
				break
			}
			refs := opened.Manifest.RunRefs
			if req.Offset > len(refs) {
				err = ErrInvalid
				break
			}
			result = map[string]any{"project_id": req.Project, "revision_id": req.Revision, "offset": req.Offset, "total": len(refs), "items": refs[req.Offset:min(req.Offset+6, len(refs))]}
		case "/internal/v1/project/drama_rewrite_available":
			var req struct {
				Project  string `json:"project_id"`
				Revision string `json:"revision_id"`
			}
			if !decode(&req) {
				return
			}
			if !ValidID(req.Project) || !ValidID(req.Revision) {
				err = ErrInvalid
				break
			}
			if s.db == nil {
				err = ErrDependency
				break
			}
			result, err = s.rewriteCapability(r.Context(), s.db, p, req.Project, req.Revision)
		case "/internal/v1/project/drama_rewrite":
			var req rewriteRequest
			if !decode(&req) {
				return
			}
			result, err = s.rewriteDrama(r.Context(), p, req)
		case "/internal/v1/project/edit":
			var audio mvAudioRequest
			if strictjson.Decode(bytes.NewReader(data), 1<<20, &audio) == nil && audio.Changes.Audio != nil {
				result, err = s.dashboardMVAudio(r.Context(), p, audio)
				break
			}
			var score scoreSourceRequest
			if strictjson.Decode(bytes.NewReader(data), 1<<20, &score) == nil && score.Changes.Source != nil {
				result, err = s.dashboardScoreSource(r.Context(), p, score)
				break
			}
			var splice spliceRequest
			if strictjson.Decode(bytes.NewReader(data), 1<<20, &splice) == nil && splice.Changes.Splice != nil {
				result, err = s.dashboardSplice(r.Context(), p, splice)
				break
			}
			var frame frameRequest
			if strictjson.Decode(bytes.NewReader(data), 1<<20, &frame) == nil && frame.Changes.Frame != nil {
				result, err = s.dashboardFrame(r.Context(), p, frame)
				break
			}
			var look shotLookRequest
			if strictjson.Decode(bytes.NewReader(data), 1<<20, &look) == nil && look.Changes.Look != nil {
				result, err = s.dashboardShotLook(r.Context(), p, look)
				break
			}
			var edit dramaEditRequest
			if strictjson.Decode(bytes.NewReader(data), 1<<20, &edit) == nil && edit.Changes.Text.Kind != "" {
				result, err = s.dashboardDramaEdit(r.Context(), p, edit)
				break
			}
			var req CommitRequest
			req, err = decodeCommit(data)
			if err == nil {
				result, err = s.DashboardEdit(r.Context(), p, req)
			}
		case "/internal/v1/project/commit_status":
			var req StatusRequest
			if !decode(&req) {
				return
			}
			result, err = s.Status(r.Context(), p, req.ProjectID, req.CommitID)
		case "/internal/v1/project/thumbnail":
			var req ThumbnailRequest
			if !decode(&req) {
				return
			}
			result, err = s.Thumbnail(r.Context(), p, req)
		case "/internal/v1/project/use_asset":
			var req UseAssetRequest
			if !decode(&req) {
				return
			}
			result, err = s.UseAsset(r.Context(), p, req)
		case "/internal/v1/project/character_import":
			var req CharacterImportRequest
			if !decode(&req) {
				return
			}
			result, err = s.CharacterImport(r.Context(), p, req)
		case "/internal/v1/project/character_review":
			var req CharacterReviewRequest
			if !decode(&req) {
				return
			}
			result, err = s.CharacterReview(r.Context(), p, req)
		case "/internal/v1/project/character_cards":
			var req CharacterCardsRequest
			if !decode(&req) {
				return
			}
			result, err = s.CharacterCards(r.Context(), p, req)
		default:
			err = ErrNotFound
		}
		if err != nil {
			reject(diag.reason, err)
			return
		}
		w.Header().Set("X-Request-Id", p.RequestID)
		_ = json.NewEncoder(w).Encode(result)
	}), nil
}
func decodeCommit(data []byte) (CommitRequest, error) {
	var request CommitRequest
	if len(data) > MaxManifestBytes || !utf8.Valid(data) {
		return request, ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if uniqueJSON(d, 0) != nil {
		return request, ErrInvalid
	}
	if _, e := d.Token(); e != io.EOF {
		return request, ErrInvalid
	}
	var envelope map[string]json.RawMessage
	if json.Unmarshal(data, &envelope) != nil {
		return request, ErrInvalid
	}
	var manifest *Manifest
	if original, ok := envelope["manifest"]; ok {
		value, e := Decode(original)
		if e != nil {
			return request, ErrInvalid
		}
		manifest = &value
		// Extensions are arbitrary namespaced JSON; the manifest decoder already
		// validates them. Exclude this opaque object from fixed-envelope shape checks.
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(original, &fields)
		delete(fields, "extensions")
		envelope["manifest"], _ = json.Marshal(fields)
		data, _ = json.Marshal(envelope)
	}
	if strictjson.Decode(bytes.NewReader(data), MaxManifestBytes, &request) != nil {
		return request, ErrInvalid
	}
	if manifest != nil {
		request.Manifest = manifest
	}
	return request, nil
}
func httpFailure(err error) (int, string) {
	status, code := 500, "INTERNAL"
	for _, v := range []struct {
		error
		status int
	}{{ErrReviewConflict, 409}, {ErrTargetMismatch, 409}, {errDuplicateDraft, 422}, {ErrReviewScope, 422}, {ErrLegacyTarget, 422}, {ErrBusy, 409}, {ErrRateLimited, 429}, {ErrLifecycleConflict, 409}, {ErrInvalid, 400}, {ErrUnsupported, 415}, {ErrTooLarge, 422}, {ErrForbidden, 403}, {ErrNotFound, 404}, {ErrConflict, 409}, {ErrIdempotency, 409}, {ErrNotReady, 409}, {ErrDependency, 503}} {
		if errors.Is(err, v.error) {
			status, code = v.status, v.Error()
			break
		}
	}
	return status, code
}
func httpError(w http.ResponseWriter, p Principal, err error) {
	status, code := httpFailure(err)
	if !ValidID(p.RequestID) {
		p.RequestID = newID()
	}
	if status == 429 {
		w.Header().Set("Retry-After", "1")
	}
	w.Header().Set("X-Request-Id", p.RequestID)
	w.WriteHeader(status)
	var details map[string]string
	var contentErr *contentValidationError
	if errors.As(err, &contentErr) {
		details = map[string]string{"document_type": "project-content", "path": contentErr.Path, "reason": contentErr.Reason}
	}
	var cursorStale *CursorStaleError
	if errors.As(err, &cursorStale) {
		details = map[string]string{"reason": "cursor_stale", "reason_code": "cursor_stale"}
	}
	var conflict *ConflictError
	if errors.As(err, &conflict) {
		details = map[string]string{"current_revision_id": conflict.CurrentRevisionID}
	}
	var worldConflict *WorldConflictError
	if errors.As(err, &worldConflict) {
		details = map[string]string{"current_asset_version_id": worldConflict.CurrentVersionID}
	}
	_ = json.NewEncoder(w).Encode(struct {
		Code      string            `json:"code"`
		Message   string            `json:"message"`
		RequestID string            `json:"request_id"`
		Details   map[string]string `json:"details,omitempty"`
	}{code, "Project request failed", p.RequestID, details})
}
