package project

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/verdantflarehub/verdantflare-app-project/internal/contentcache"
	"mime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/verdantflarehub/verdantflare-app-project/internal/coordination"
	"github.com/verdantflarehub/verdantflare-app-project/migrations"
)

type Service struct {
	crewReviewKey   []byte
	creationEnabled bool
	rewriter        *textRewriter
	cacheOnce       sync.Once
	cache           *contentcache.Cache
	derived         *contentcache.Cache
	db              *pgxpool.Pool
	content         Artifact
	assets          AssetResolver
	workers         chan struct{}
	coord           *coordination.Engine
}

func NewService(ctx context.Context, db *pgxpool.Pool, content Artifact, assets AssetResolver, coord *coordination.Engine) (*Service, error) {
	if db == nil || content == nil || assets == nil || coord == nil || coord.Store == nil || coord.Store.DB != db || coord.Store.Domain != "project" {
		return nil, ErrInvalid
	}
	if err := migrations.Check(ctx, db); err != nil {
		return nil, err
	}
	if err := migrations.CheckLifecycle(ctx, db); err != nil {
		return nil, err
	}
	if err := migrations.CheckSetReview(ctx, db); err != nil {
		return nil, err
	}
	if err := migrations.CheckCreationSpace(ctx, db); err != nil {
		return nil, err
	}
	s := &Service{db: db, content: content, assets: assets, coord: coord, workers: make(chan struct{}, 8)}
	return s, nil
}

type queryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func role(ctx context.Context, q queryer, p Principal, projectID string) (string, error) {
	if !p.Valid() || !ValidID(projectID) {
		return "", ErrForbidden
	}
	var value string
	err := q.QueryRow(ctx, "SELECT m.role FROM studio.project_members m JOIN studio.projects p USING(organization_id,project_id) WHERE m.organization_id=$1 AND m.project_id=$2 AND m.subject_id=$3 AND NOT p.deleted", p.OrganizationID, projectID, p.SubjectID).Scan(&value)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrForbidden
	}
	return value, err
}
func writable(ctx context.Context, q queryer, p Principal, id string) error {
	v, e := role(ctx, q, p, id)
	if e != nil {
		return e
	}
	if v != "owner" && v != "editor" {
		return ErrForbidden
	}
	return nil
}
func advisory(ctx context.Context, tx pgx.Tx, key string) error {
	_, e := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", key)
	return e
}
func audit(ctx context.Context, tx pgx.Tx, p Principal, action, id string) error {
	_, e := tx.Exec(ctx, "INSERT INTO studio.project_events(event_id,organization_id,subject_id,request_id,action,resource_id) VALUES($1,$2,$3,$4,$5,$6)", newID(), p.OrganizationID, p.SubjectID, p.RequestID, action, id)
	return e
}

type commitRecord struct {
	ProjectID, CommitID, Actor, Hash, Expected, Revision, State, Error string
	Plan                                                               preparePlan
	Result                                                             *Result
}

func loadCommit(ctx context.Context, q queryer, org, id, commit string) (commitRecord, error) {
	c := commitRecord{ProjectID: id, CommitID: commit}
	var plan, result []byte
	e := q.QueryRow(ctx, `SELECT created_by::text,request_sha256,COALESCE(expected_revision_id::text,''),revision_id::text,state,plan,result,COALESCE(error_code,'') FROM studio.project_commits WHERE organization_id=$1 AND project_id=$2 AND commit_id=$3`, org, id, commit).Scan(&c.Actor, &c.Hash, &c.Expected, &c.Revision, &c.State, &plan, &result, &c.Error)
	if errors.Is(e, pgx.ErrNoRows) {
		return c, ErrNotFound
	}
	if e != nil {
		return c, e
	}
	if e = json.Unmarshal(plan, &c.Plan); e != nil {
		return c, e
	}
	if result != nil {
		e = json.Unmarshal(result, &c.Result)
	}
	return c, e
}
func (s *Service) insertCommit(ctx context.Context, tx pgx.Tx, p Principal, c commitRecord) error {
	// Bind the business operation to the admitted epoch in its first durable
	// record, before any content write, remote request or recovery can observe it.
	operation := coordination.Operation{Coordinator: "project", OrganizationID: p.OrganizationID, SubjectID: p.SubjectID, ResourceID: c.ProjectID, CommitID: c.CommitID, RequestHash: c.Hash, Fence: s.coord.Store.Fence}
	if !operation.Valid() {
		return coordination.ErrInvalid
	}
	c.Plan.Operation = &operation
	plan, e := json.Marshal(c.Plan)
	if e != nil {
		return e
	}
	_, e = tx.Exec(ctx, `INSERT INTO studio.project_commits(organization_id,project_id,commit_id,created_by,request_sha256,expected_revision_id,revision_id,plan) VALUES($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,$7,$8)`, p.OrganizationID, c.ProjectID, c.CommitID, p.SubjectID, c.Hash, c.Expected, c.Revision, plan)
	return e
}

func creationGroup(groups []Group, id, subject string, diag *createDiagnostic) *Group {
	for i := range groups {
		if groups[i].ID == id {
			if groups[i].Members[subject] != "creator" {
				diag.reason = "creator_role_required"
				return nil
			}
			return &groups[i]
		}
	}
	diag.reason = "group_not_found"
	return nil
}

func (s *Service) Create(ctx context.Context, p Principal, r CreateRequest) (Result, error) {
	return s.create(ctx, p, r, &createDiagnostic{})
}

func (s *Service) create(ctx context.Context, p Principal, r CreateRequest, diag *createDiagnostic) (Result, error) {
	return s.createProject(ctx, p, r, diag, false)
}

func (s *Service) createProject(ctx context.Context, p Principal, r CreateRequest, diag *createDiagnostic, space bool) (Result, error) {
	diag.reason = "invalid_principal"
	if !p.Valid() {
		return Result{}, ErrForbidden
	}
	diag.reason = "invalid_commit_id"
	if !ValidID(r.CommitID) {
		return Result{}, ErrInvalid
	}
	diag.reason = "invalid_request"
	hash, e := digest(r)
	if e != nil {
		return Result{}, ErrInvalid
	}
	diag.reason = "begin_transaction"
	tx, e := s.db.Begin(ctx)
	if e != nil {
		return Result{}, e
	}
	defer tx.Rollback(context.Background())
	diag.reason = "lookup_commit"
	if space {
		if e = advisory(ctx, tx, "creation-space:"+p.OrganizationID+":"+p.SubjectID); e != nil {
			return Result{}, e
		}
		existing, err := findCreationSpace(ctx, tx, p)
		if err != nil {
			return Result{}, err
		}
		if existing.project != "" {
			if err = tx.Commit(ctx); err != nil {
				return Result{}, err
			}
			if existing.ready {
				return Result{ProjectID: existing.project}, nil
			}
			return s.resume(ctx, p, existing.project, existing.commit)
		}
	}
	if e = advisory(ctx, tx, "create:"+p.OrganizationID+":"+p.SubjectID+":"+r.CommitID); e != nil {
		return Result{}, e
	}
	var id, prior string
	e = tx.QueryRow(ctx, "SELECT project_id::text,request_sha256 FROM studio.project_create_requests WHERE organization_id=$1 AND subject_id=$2 AND commit_id=$3", p.OrganizationID, p.SubjectID, r.CommitID).Scan(&id, &prior)
	if e == nil {
		if space || prior != hash {
			diag.reason = "commit_conflict"
			return Result{}, ErrIdempotency
		}
	} else if errors.Is(e, pgx.ErrNoRows) {
		id = newID()
		diag.reason = "invalid_initial_content"
		plan, err := initial(r, id)
		if err != nil {
			return Result{}, err
		}
		if source := r.SourceWork; source != nil {
			if _, err = role(ctx, tx, p, source.ProjectID); err != nil {
				return Result{}, err
			}
			m, _, err := revision(ctx, tx, p.OrganizationID, source.ProjectID, source.RevisionID)
			if err != nil {
				return Result{}, err
			}
			if err = validateSourceWork(m, r); err != nil {
				return Result{}, err
			}
			if m.Category == "music" {
				board, _ := readWorkbench(m)
				file := board[source.Object]["selected"]
				for _, f := range m.Files {
					if f.ID == file.Value {
						meta, e := s.content.Metadata(ctx, p, f.Content, Access{ProjectID: source.ProjectID, RevisionID: source.RevisionID})
						if e != nil {
							return Result{}, e
						}
						if meta.Size <= 0 || !strings.HasPrefix(meta.MIME, "audio/") {
							return Result{}, ErrInvalid
						}
					}
				}
			}
		}
		diag.reason = "insert_project"
		if _, e = tx.Exec(ctx, "INSERT INTO studio.projects(project_id,organization_id,owner_id,name,category,creation_space) VALUES($1,$2,$3,$4,$5,$6)", id, p.OrganizationID, p.SubjectID, r.Name, r.Category, space); e != nil {
			return Result{}, e
		}
		if _, e = tx.Exec(ctx, "INSERT INTO studio.project_members(organization_id,project_id,subject_id,role) VALUES($1,$2,$3,'owner')", p.OrganizationID, id, p.SubjectID); e != nil {
			return Result{}, e
		}
		if r.GroupID != "" {
			diag.reason = "invalid_group_id"
			if !ValidID(r.GroupID) {
				return Result{}, ErrInvalid
			}
			diag.reason = "lookup_group"
			if e = advisory(ctx, tx, "groups:"+p.OrganizationID); e != nil {
				return Result{}, e
			}
			groups, err := groupsFor(ctx, tx, p.OrganizationID)
			if err != nil {
				return Result{}, err
			}
			target := creationGroup(groups, r.GroupID, p.SubjectID, diag)
			if target == nil {
				return Result{}, ErrForbidden
			}
			diag.reason = "grant_group"
			target.Grants[id] = "editor"
			if _, e = tx.Exec(ctx, "UPDATE studio.project_groups SET grants=$3,revision=revision+1 WHERE organization_id=$1 AND group_id=$2", p.OrganizationID, target.ID, target.Grants); e != nil {
				return Result{}, e
			}
			diag.reason = "sync_group"
			for member := range target.Members {
				if member != p.SubjectID {
					if e = s.syncGroup(ctx, tx, p, groups, id, member); e != nil {
						return Result{}, e
					}
				}
			}
		}
		diag.reason = "record_request"
		if _, e = tx.Exec(ctx, "INSERT INTO studio.project_create_requests(organization_id,subject_id,commit_id,project_id,request_sha256) VALUES($1,$2,$3,$4,$5)", p.OrganizationID, p.SubjectID, r.CommitID, id, hash); e != nil {
			return Result{}, e
		}
		diag.reason = "insert_commit"
		if e = s.insertCommit(ctx, tx, p, commitRecord{ProjectID: id, CommitID: r.CommitID, Hash: hash, Revision: newID(), Plan: plan}); e != nil {
			return Result{}, e
		}
		diag.reason = "audit"
		if e = audit(ctx, tx, p, "project.prepare", id); e != nil {
			return Result{}, e
		}
	} else {
		return Result{}, e
	}
	diag.reason = "commit_transaction"
	if e = tx.Commit(ctx); e != nil {
		return Result{}, e
	}
	diag.reason = "resume"
	return s.resume(ctx, p, id, r.CommitID)
}
func (s *Service) Commit(ctx context.Context, p Principal, r CommitRequest) (Result, error) {
	if r.Changes != nil && r.Changes.CreativeExport != nil {
		return s.commitWithPreparation(ctx, p, r, false, prepareExport)
	}
	if r.Changes != nil && r.Changes.Workbench != nil {
		return s.commitWithPreparation(ctx, p, r, false, prepareWorkbench(false))
	}
	return s.commit(ctx, p, r, false)
}
func (s *Service) commit(ctx context.Context, p Principal, r CommitRequest, publication bool) (Result, error) {
	return s.commitWithPreparation(ctx, p, r, publication, changed)
}
func (s *Service) commitWithPreparation(ctx context.Context, p Principal, r CommitRequest, publication bool, prepare func(Manifest, CommitRequest) (preparePlan, error)) (Result, error) {
	return s.commitPrepared(ctx, p, r, r, publication, prepare)
}
func (s *Service) commitPrepared(ctx context.Context, p Principal, r CommitRequest, original any, publication bool, prepare func(Manifest, CommitRequest) (preparePlan, error)) (Result, error) {
	return s.commitPreparedTx(ctx, p, r, original, publication, func(_ pgx.Tx, m Manifest, c CommitRequest) (preparePlan, error) {
		return prepare(m, c)
	})
}
func (s *Service) commitPreparedTx(ctx context.Context, p Principal, r CommitRequest, original any, publication bool, prepare func(pgx.Tx, Manifest, CommitRequest) (preparePlan, error)) (Result, error) {
	if !ValidID(r.ProjectID) || !ValidID(r.ExpectedRevisionID) || !ValidID(r.CommitID) {
		return Result{}, ErrInvalid
	}
	if e := writable(ctx, s.db, p, r.ProjectID); e != nil {
		return Result{}, e
	}
	data, e := json.Marshal(original)
	maxRequest := MaxManifestBytes
	if publication {
		maxRequest = 2*MaxManifestBytes + 4096
	}
	if e != nil || len(data) > maxRequest {
		return Result{}, ErrInvalid
	}
	hash, e := digest(original)
	if e != nil {
		return Result{}, ErrInvalid
	}
	r, take, e := s.prepareMediaUpdates(ctx, p, r)
	if e != nil {
		return Result{}, e
	}
	tx, e := s.db.Begin(ctx)
	if e != nil {
		return Result{}, e
	}
	defer tx.Rollback(context.Background())
	if e = advisory(ctx, tx, "commit:"+p.OrganizationID+":"+r.ProjectID+":"+r.CommitID); e != nil {
		return Result{}, e
	}
	if e = lockActive(ctx, tx, p, r.ProjectID); e != nil {
		return Result{}, e
	}
	// Only the server-built audio operation can write to a creation space.
	if _, personal := original.(personalAudio); personal {
		space, err := findCreationSpace(ctx, tx, p)
		if err != nil {
			return Result{}, err
		}
		if !s.creationEnabled || !space.ready || space.project != r.ProjectID {
			return Result{}, ErrForbidden
		}
	} else if e = requireOrdinaryProject(ctx, tx, p, r.ProjectID); e != nil {
		return Result{}, e
	}
	if e = writable(ctx, tx, p, r.ProjectID); e != nil {
		return Result{}, e
	}
	c, e := loadCommit(ctx, tx, p.OrganizationID, r.ProjectID, r.CommitID)
	if e == nil {
		if c.Actor != p.SubjectID {
			return Result{}, ErrForbidden
		}
		if c.Hash != hash {
			return Result{}, ErrIdempotency
		}
	} else if errors.Is(e, ErrNotFound) {
		previous, _, err := revision(ctx, tx, p.OrganizationID, r.ProjectID, r.ExpectedRevisionID)
		if err != nil {
			return Result{}, err
		}
		var plan preparePlan
		if take != nil {
			if _, ordinary := original.(CommitRequest); !ordinary || publication {
				return Result{}, ErrForbidden
			}
			plan, err = s.prepareDramaTake(ctx, tx, p, previous, r, *take)
		} else if publication {
			if err = publicationChange(previous, r); err == nil {
				plan, err = changedWithInlineLimit(previous, r, MaxManifestBytes)
			}
		} else {
			plan, err = prepare(tx, previous, r)
		}
		if err != nil {
			return Result{}, err
		}
		// Formal shooting is bound to the exact server-written revision.
		// Even a run_refs-only save would detach the approval or pending task.
		if previous.Category == "creative_video" && plan.Film == nil {
			phase, e := productionPhase(ctx, tx, p.OrganizationID, r.ProjectID, r.ExpectedRevisionID)
			if e != nil {
				return Result{}, e
			}
			switch phase {
			case "":
			case "planned", "preview", "approved", "submitted":
				return Result{}, ErrConflict
			default:
				// Retain the existing limits on independent creation after a shoot.
				if plan.MVAudio != nil || (r.Changes != nil && (r.Changes.Workbench != nil || r.Changes.CreativeExport != nil)) {
					return Result{}, ErrConflict
				}
			}
		}
		if !publication {
			plan.DirectorTrace, err = readDirectorBatch(previous, r)
			if err != nil {
				return Result{}, err
			}
		}
		c = commitRecord{ProjectID: r.ProjectID, CommitID: r.CommitID, Hash: hash, Expected: r.ExpectedRevisionID, Revision: newID(), Plan: plan}
		if e = s.insertCommit(ctx, tx, p, c); e != nil {
			return Result{}, e
		}
	} else {
		return Result{}, e
	}
	if e = tx.Commit(ctx); e != nil {
		return Result{}, e
	}
	return s.resume(ctx, p, r.ProjectID, r.CommitID)
}
func revision(ctx context.Context, q queryer, org, project, id string) (Manifest, ContentRef, error) {
	var m Manifest
	var ref ContentRef
	var a, b []byte
	e := q.QueryRow(ctx, "SELECT manifest_json,manifest_ref FROM studio.project_revisions WHERE organization_id=$1 AND project_id=$2 AND revision_id=$3", org, project, id).Scan(&a, &b)
	if errors.Is(e, pgx.ErrNoRows) {
		return m, ref, ErrNotFound
	}
	if e != nil {
		return m, ref, e
	}
	if e = json.Unmarshal(a, &m); e != nil {
		return m, ref, e
	}
	e = json.Unmarshal(b, &ref)
	return m, ref, e
}
func (s *Service) savePlan(ctx context.Context, p Principal, c commitRecord) error {
	b, e := json.Marshal(c.Plan)
	if e != nil {
		return e
	}
	_, e = s.db.Exec(ctx, "UPDATE studio.project_commits SET plan=$1,updated_at=now() WHERE organization_id=$2 AND project_id=$3 AND commit_id=$4 AND state='preparing'", b, p.OrganizationID, c.ProjectID, c.CommitID)
	return e
}
func (s *Service) terminal(ctx context.Context, p Principal, c commitRecord, state string, cause error) (Result, error) {
	if e := s.registerOperation(ctx, p, &c); e != nil {
		return Result{}, e
	}
	tx, e := s.db.Begin(ctx)
	if e != nil {
		return Result{}, e
	}
	defer tx.Rollback(context.Background())
	var current string
	if e = tx.QueryRow(ctx, "SELECT state FROM studio.project_commits WHERE organization_id=$1 AND project_id=$2 AND commit_id=$3 FOR UPDATE", p.OrganizationID, c.ProjectID, c.CommitID).Scan(&current); e != nil {
		return Result{}, e
	}
	if current != "preparing" {
		return Result{}, ErrIdempotency
	}
	code := cause.Error()
	var contentErr *contentValidationError
	if errors.As(cause, &contentErr) {
		code = ErrInvalid.Error()
	}
	_, e = tx.Exec(ctx, "UPDATE studio.project_commits SET state=$1,error_code=$2,updated_at=now() WHERE organization_id=$3 AND project_id=$4 AND commit_id=$5 AND state='preparing'", state, code, p.OrganizationID, c.ProjectID, c.CommitID)
	if e != nil {
		return Result{}, e
	}
	if e = audit(ctx, tx, p, "project."+state, c.Revision); e != nil {
		return Result{}, e
	}
	if e = s.coord.Store.FinishTx(ctx, tx, s.operation(p, c), "cancelled"); e != nil {
		return Result{}, e
	}
	if e = tx.Commit(ctx); e != nil {
		return Result{}, e
	}
	return Result{}, cause
}
func (s *Service) resume(ctx context.Context, p Principal, id, commit string) (Result, error) {
	select {
	case s.workers <- struct{}{}:
		defer func() { <-s.workers }()
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
	// Dedicated connection: an authority callback must not wait for a pool whose
	// connections are all held by commit workers. Closing also releases the lock.
	lock, e := pgx.ConnectConfig(ctx, s.db.Config().ConnConfig.Copy())
	if e != nil {
		return Result{}, e
	}
	defer lock.Close(context.Background())
	if _, e = lock.Exec(ctx, "SELECT pg_advisory_lock(hashtextextended($1,0))", "execute:"+p.OrganizationID+":"+id+":"+commit); e != nil {
		return Result{}, e
	}
	c, e := loadCommit(ctx, s.db, p.OrganizationID, id, commit)
	if e != nil {
		return Result{}, e
	}
	if c.Actor != p.SubjectID {
		return Result{}, ErrForbidden
	}
	if c.State == "preparing" && !s.validOperation(p, c) {
		return Result{}, coordination.ErrFenced
	}
	if e = writable(ctx, s.db, p, id); e != nil {
		if c.State == "preparing" && errors.Is(e, ErrForbidden) {
			return s.terminal(ctx, p, c, "failed", e)
		}
		return Result{}, e
	}
	switch c.State {
	case "committed":
		return *c.Result, nil
	case "conflict":
		var current string
		if e = s.db.QueryRow(ctx, "SELECT head_revision_id::text FROM studio.projects WHERE organization_id=$1 AND project_id=$2", p.OrganizationID, id).Scan(&current); e != nil {
			return Result{}, e
		}
		return Result{}, &ConflictError{CurrentRevisionID: current}
	case "failed":
		return Result{}, errorCode(c.Error)
	}
	var head string
	if e = s.db.QueryRow(ctx, "SELECT COALESCE(head_revision_id::text,'') FROM studio.projects WHERE organization_id=$1 AND project_id=$2 AND NOT deleted", p.OrganizationID, id).Scan(&head); e != nil {
		return Result{}, e
	}
	if head != c.Expected {
		return s.terminal(ctx, p, c, "conflict", &ConflictError{CurrentRevisionID: head})
	}
	if e = s.executeMVAudio(ctx, p, &c); e != nil {
		if errors.Is(e, ErrInvalid) || errors.Is(e, ErrNotFound) || errors.Is(e, ErrForbidden) || errors.Is(e, ErrTooLarge) {
			return s.terminal(ctx, p, c, "failed", e)
		}
		return Result{}, e
	}
	if e = s.executeFrameMask(ctx, p, &c); e != nil {
		if errors.Is(e, ErrInvalid) || errors.Is(e, ErrNotFound) || errors.Is(e, ErrForbidden) || errors.Is(e, ErrTooLarge) {
			return s.terminal(ctx, p, c, "failed", e)
		}
		return Result{}, e
	}
	if e = s.executeExport(ctx, p, &c); e != nil {
		if errors.Is(e, ErrInvalid) || errors.Is(e, ErrNotFound) || errors.Is(e, ErrForbidden) || errors.Is(e, ErrTooLarge) {
			return s.terminal(ctx, p, c, "failed", e)
		}
		return Result{}, e
	}
	if e = s.executeFilmCut(ctx, p, &c); e != nil {
		if errors.Is(e, ErrInvalid) || errors.Is(e, ErrNotFound) || errors.Is(e, ErrForbidden) || errors.Is(e, ErrTooLarge) {
			return s.terminal(ctx, p, c, "failed", e)
		}
		return Result{}, e
	}
	if e = s.executeCharacterImport(ctx, p, &c); e != nil {
		if errors.Is(e, ErrInvalid) || errors.Is(e, ErrNotFound) || errors.Is(e, ErrForbidden) || errors.Is(e, ErrTooLarge) {
			return s.terminal(ctx, p, c, "failed", e)
		}
		return Result{}, e
	}
	for i, w := range c.Plan.Writes {
		if w.Content != nil {
			continue
		}
		v, err := s.content.Write(ctx, p, id, w)
		if err != nil {
			return Result{}, err
		}
		if !v.ContentRef.Valid() || v.OrganizationID != p.OrganizationID || v.Source.ProjectID != id {
			return Result{}, ErrDependency
		}
		c.Plan.Writes[i].Content = &v.ContentRef
		for j := range c.Plan.Manifest.Files {
			if c.Plan.Manifest.Files[j].ID == w.FileID {
				c.Plan.Manifest.Files[j].Content = v.ContentRef
			}
		}
		if e = s.savePlan(ctx, p, c); e != nil {
			return Result{}, e
		}
	}
	if c.Plan.Manifest.Validate() != nil {
		return s.terminal(ctx, p, c, "failed", ErrInvalid)
	}
	if e = s.guardSetReviews(ctx, p, c); e != nil {
		if errors.Is(e, ErrInvalid) || errors.Is(e, ErrForbidden) || errors.Is(e, ErrTargetMismatch) {
			return s.terminal(ctx, p, c, "failed", e)
		}
		return Result{}, e
	}
	refs, e := s.checkContentsWithPlan(ctx, p, c.Plan.Manifest, c.Expected, c.Plan)
	if e != nil {
		if errors.Is(e, ErrInvalid) || errors.Is(e, ErrNotFound) || errors.Is(e, ErrForbidden) {
			return s.terminal(ctx, p, c, "failed", e)
		}
		return Result{}, e
	}
	if c.Plan.ManifestRef == nil {
		b, err := json.Marshal(c.Plan.Manifest)
		if err != nil || len(b) > MaxManifestBytes {
			return s.terminal(ctx, p, c, "failed", ErrInvalid)
		}
		v, err := s.content.Write(ctx, p, id, TextWrite{WriteID: c.Plan.ManifestWriteID, Text: string(b), MIME: "application/json"})
		if err != nil {
			return Result{}, err
		}
		if !v.ContentRef.Valid() || v.OrganizationID != p.OrganizationID || v.Source.ProjectID != id {
			return Result{}, ErrDependency
		}
		c.Plan.ManifestRef = &v.ContentRef
	}
	refs = append(refs, *c.Plan.ManifestRef)
	c.Plan.Refs = uniqueRefs(refs)
	if e = s.savePlan(ctx, p, c); e != nil {
		return Result{}, e
	}
	if e = s.content.Retain(ctx, p, RetentionOwner{Kind: "project_revision", ID: c.Revision, CommitID: commit}, c.Plan.Refs); e != nil {
		if errors.Is(e, ErrForbidden) {
			return s.terminal(ctx, p, c, "failed", e)
		}
		return Result{}, e
	}
	if e = s.reserve(ctx, p, &c); e != nil {
		if errors.Is(e, coordination.ErrDenied) || errors.Is(e, ErrForbidden) {
			return s.terminal(ctx, p, c, "failed", ErrForbidden)
		}
		return Result{}, e
	}
	return s.publish(ctx, p, c)
}
func errorCode(code string) error {
	for _, e := range []error{ErrInvalid, ErrNotFound, ErrForbidden, ErrConflict, ErrNotReady, ErrTooLarge, ErrReviewConflict, ErrTargetMismatch, ErrReviewScope, ErrLegacyTarget} {
		if code == e.Error() {
			return e
		}
	}
	return ErrDependency
}
func uniqueRefs(refs []ContentRef) []ContentRef {
	seen := map[ContentRef]bool{}
	out := []ContentRef{}
	for _, r := range refs {
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.StoreID != b.StoreID {
			return a.StoreID < b.StoreID
		}
		if a.ArtifactID != b.ArtifactID {
			return a.ArtifactID < b.ArtifactID
		}
		return a.VersionID < b.VersionID
	})
	return out
}
func (s *Service) checkContents(ctx context.Context, p Principal, m Manifest, base string) ([]ContentRef, error) {
	return s.checkContentsWithPlan(ctx, p, m, base, preparePlan{})
}
func (s *Service) checkContentsWithPlan(ctx context.Context, p Principal, m Manifest, base string, plan preparePlan) ([]ContentRef, error) {
	refs := []ContentRef{}
	var dramaData []byte
	var prior Manifest
	previous := map[ContentRef]bool{}
	if base != "" {
		old, _, e := revision(ctx, s.db, p.OrganizationID, m.ProjectID, base)
		if e != nil {
			return nil, e
		}
		prior = old
		for _, f := range old.Files {
			previous[f.Content] = true
		}
	}
	domains := map[string]bool{}
	for _, d := range m.DomainDocuments {
		domains[d.FileID] = true
	}
	for _, f := range m.Files {
		access := Access{}
		if previous[f.Content] {
			access = Access{ProjectID: m.ProjectID, RevisionID: base}
		}
		v, e := s.content.Metadata(ctx, p, f.Content, access)
		if e != nil {
			return nil, e
		}
		if v.ContentRef != f.Content || v.OrganizationID != p.OrganizationID {
			return nil, ErrDependency
		}
		mt, _, e := mime.ParseMediaType(v.MIME)
		if e != nil {
			return nil, ErrInvalid
		}
		if f.ID == m.EntryDocumentID || domains[f.ID] {
			if (f.ID == m.EntryDocumentID && mt != "text/markdown" && mt != "text/plain") || (domains[f.ID] && mt != "application/json") {
				return nil, ErrInvalid
			}
			data, e := s.content.Read(ctx, p, f.Content, access, MaxManifestBytes)
			if e != nil {
				return nil, e
			}
			if !utf8.Valid(data) || (domains[f.ID] && !json.Valid(data)) {
				return nil, ErrInvalid
			}
			for _, document := range m.DomainDocuments {
				if document.FileID == f.ID && document.Type == "project-content" {
					dramaData = data
				}
			}
		}
		refs = append(refs, f.Content)
	}
	if p.ReviewOrigin != "human_interactive" {
		if err := protectFilmFrames(prior, m, dramaData); err != nil {
			return nil, err
		}
	}
	if err := checkAssetTargets(m, dramaData); err != nil {
		return nil, err
	}
	if err := s.checkDramaRevision(ctx, p, m, base, dramaData); err != nil {
		return nil, err
	}
	if err := s.checkImageRevision(ctx, p, m, base, dramaData); err != nil {
		return nil, err
	}
	if err := s.checkCreativeRevision(ctx, p, m, base, dramaData); err != nil {
		return nil, err
	}
	if err := s.checkCharacterRevision(ctx, p, m, base, dramaData, plan); err != nil {
		return nil, err
	}
	for _, a := range m.AssetRefs {
		if s.assets == nil {
			return nil, ErrDependency
		}
		more, e := s.assets.References(ctx, p, a)
		if e != nil {
			return nil, e
		}
		for _, r := range more {
			if !r.Valid() {
				return nil, ErrDependency
			}
		}
		refs = append(refs, more...)
	}
	if len(uniqueRefs(refs)) > MaxFiles {
		return nil, ErrInvalid
	}
	return refs, nil
}
func (s *Service) publish(ctx context.Context, p Principal, c commitRecord) (Result, error) {
	tx, e := s.db.Begin(ctx)
	if e != nil {
		return Result{}, e
	}
	defer tx.Rollback(context.Background())
	var current string
	if e = tx.QueryRow(ctx, "SELECT state FROM studio.project_commits WHERE organization_id=$1 AND project_id=$2 AND commit_id=$3 FOR UPDATE", p.OrganizationID, c.ProjectID, c.CommitID).Scan(&current); e != nil {
		return Result{}, e
	}
	if current != "preparing" {
		return Result{}, ErrIdempotency
	}
	// Lock membership too: revocation cannot commit between this check and head publication.
	var member string
	e = tx.QueryRow(ctx, "SELECT role FROM studio.project_members WHERE organization_id=$1 AND project_id=$2 AND subject_id=$3 FOR SHARE", p.OrganizationID, c.ProjectID, p.SubjectID).Scan(&member)
	if errors.Is(e, pgx.ErrNoRows) || e == nil && (member != "owner" && member != "editor") {
		return Result{}, ErrForbidden
	}
	if e != nil {
		return Result{}, e
	}
	var head string
	var deleted bool
	e = tx.QueryRow(ctx, "SELECT COALESCE(head_revision_id::text,''),deleted FROM studio.projects WHERE organization_id=$1 AND project_id=$2 FOR UPDATE", p.OrganizationID, c.ProjectID).Scan(&head, &deleted)
	if e == nil && deleted {
		return Result{}, ErrForbidden
	}
	if e != nil {
		return Result{}, e
	}
	if head != c.Expected {
		_ = tx.Rollback(ctx)
		return s.terminal(ctx, p, c, "conflict", &ConflictError{CurrentRevisionID: head})
	}
	// Crew decisions hold a shared project lock. Recheck both picks while
	// publishing under the exclusive head lock, including after recovery.
	if splice := c.Plan.Splice; splice != nil {
		if _, _, err := splice.selections(ctx, tx, p, c.ProjectID); err != nil {
			_ = tx.Rollback(ctx)
			if errors.Is(err, ErrConflict) {
				return s.terminal(ctx, p, c, "conflict", err)
			}
			return Result{}, err
		}
	}
	if e = c.Plan.lockMusicSource(ctx, tx, p); e != nil {
		_ = tx.Rollback(ctx)
		if errors.Is(e, ErrConflict) {
			return s.terminal(ctx, p, c, "conflict", e)
		}
		if errors.Is(e, ErrForbidden) {
			return s.terminal(ctx, p, c, "failed", e)
		}
		return Result{}, e
	}
	result := Result{ProjectID: c.ProjectID, RevisionID: c.Revision, ManifestRef: *c.Plan.ManifestRef, Manifest: c.Plan.Manifest, Invalidated: c.Plan.Invalidated}
	ref, _ := json.Marshal(result.ManifestRef)
	manifest, _ := json.Marshal(result.Manifest)
	data, _ := json.Marshal(result)
	_, e = tx.Exec(ctx, `INSERT INTO studio.project_revisions(revision_id,organization_id,project_id,parent_revision_id,manifest_ref,manifest_json,created_by,commit_id) VALUES($1,$2,$3,NULLIF($4,'')::uuid,$5,$6,$7,$8)`, c.Revision, p.OrganizationID, c.ProjectID, c.Expected, ref, manifest, p.SubjectID, c.CommitID)
	if e != nil {
		return Result{}, e
	}
	if e = s.publishReview(ctx, tx, p, c); e != nil {
		if errors.Is(e, ErrReviewConflict) {
			_ = tx.Rollback(ctx)
			return s.terminal(ctx, p, c, "failed", e)
		}
		return Result{}, e
	}
	_, e = tx.Exec(ctx, "UPDATE studio.projects SET head_revision_id=$1,name=$2,category=$3,status=$4 WHERE organization_id=$5 AND project_id=$6", c.Revision, result.Manifest.Name, result.Manifest.Category, result.Manifest.Status, p.OrganizationID, c.ProjectID)
	if e != nil {
		return Result{}, e
	}
	_, e = tx.Exec(ctx, "UPDATE studio.project_commits SET state='committed',result=$1,updated_at=now() WHERE organization_id=$2 AND project_id=$3 AND commit_id=$4", data, p.OrganizationID, c.ProjectID, c.CommitID)
	if e != nil {
		return Result{}, e
	}
	if e = audit(ctx, tx, p, "project.commit", c.Revision); e != nil {
		return Result{}, e
	}
	if e = s.coord.Store.FinishTx(ctx, tx, s.operation(p, c), "committed"); e != nil {
		return Result{}, e
	}
	if e = tx.Commit(ctx); e != nil {
		return Result{}, e
	}
	return result, nil
}
func (s *Service) Status(ctx context.Context, p Principal, id, commit string) (CommitStatus, error) {
	if !ValidID(commit) {
		return CommitStatus{}, ErrInvalid
	}
	member, e := role(ctx, s.db, p, id)
	if e != nil {
		return CommitStatus{}, e
	}
	c, e := loadCommit(ctx, s.db, p.OrganizationID, id, commit)
	if e != nil {
		return CommitStatus{}, e
	}
	if c.Actor != p.SubjectID && member != "owner" {
		return CommitStatus{}, ErrForbidden
	}
	status := CommitStatus{State: c.State, RequestHash: c.Hash, Result: c.Result, ErrorCode: c.Error}
	if c.State == "conflict" {
		if e = s.db.QueryRow(ctx, "SELECT head_revision_id::text FROM studio.projects WHERE organization_id=$1 AND project_id=$2", p.OrganizationID, id).Scan(&status.CurrentRevisionID); e != nil {
			return CommitStatus{}, e
		}
	}
	return status, nil
}

// Resolve preflight, open and pinned content reads against the same revision.
// The system creates creation.md before any user input. Only that immutable
// revision is a project read receipt for a non-member in the organization.
// Later revisions may contain voice profiles and private reference audio.
func (s *Service) readRevision(ctx context.Context, p Principal, req OpenRequest) (string, error) {
	if !p.Valid() || !ValidID(req.ProjectID) {
		return "", ErrForbidden
	}
	if req.RevisionID != "" && !ValidID(req.RevisionID) {
		return "", ErrInvalid
	}
	if s.db == nil {
		return "", ErrDependency
	}
	var member, selected string
	var ready bool
	err := s.db.QueryRow(ctx, `SELECT COALESCE(m.role,''), p.head_revision_id IS NOT NULL, COALESCE(r.revision_id::text,'')
 FROM studio.projects p
 LEFT JOIN studio.project_members m ON m.organization_id=p.organization_id AND m.project_id=p.project_id AND m.subject_id=$3
 LEFT JOIN studio.project_revisions r ON r.organization_id=p.organization_id AND r.project_id=p.project_id
 AND r.revision_id=CASE WHEN m.subject_id IS NULL THEN (
   SELECT first_rev.revision_id FROM studio.project_create_requests c
   JOIN studio.project_revisions first_rev USING (organization_id,project_id,commit_id)
   WHERE c.organization_id=p.organization_id AND c.project_id=p.project_id AND c.subject_id=p.owner_id
   AND first_rev.parent_revision_id IS NULL
 ) ELSE COALESCE(NULLIF($4::text,'')::uuid,p.head_revision_id) END
 WHERE p.organization_id=$1 AND p.project_id=$2 AND NOT p.deleted AND (m.subject_id IS NOT NULL OR p.creation_space)`,
		p.OrganizationID, req.ProjectID, p.SubjectID, req.RevisionID).Scan(&member, &ready, &selected)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrForbidden
	}
	if err != nil {
		return "", err
	}
	if req.RequireWrite && member != "owner" && member != "editor" {
		return "", ErrForbidden
	}
	if !ready {
		return "", ErrNotReady
	}
	if member == "" && req.RevisionID != "" && selected != req.RevisionID {
		return "", ErrForbidden
	}
	if selected == "" {
		return "", ErrNotFound
	}
	return selected, nil
}

func (s *Service) Open(ctx context.Context, p Principal, id, selected string) (OpenResult, error) {
	selected, e := s.readRevision(ctx, p, OpenRequest{ProjectID: id, RevisionID: selected})
	if e != nil {
		return OpenResult{}, e
	}
	projection, ref, e := revision(ctx, s.db, p.OrganizationID, id, selected)
	if e != nil {
		return OpenResult{}, e
	}
	data, e := s.cachedRead(ctx, p, ref, Access{ProjectID: id, RevisionID: selected}, MaxManifestBytes)
	if e != nil {
		return OpenResult{}, e
	}
	m, e := Decode(data)
	if e != nil || m.ProjectID != id {
		return OpenResult{}, ErrNotReady
	}
	a, _ := digest(m)
	b, _ := digest(projection)
	if a != b {
		return OpenResult{}, ErrNotReady
	}
	var parent string
	var created time.Time
	if e = s.db.QueryRow(ctx, "SELECT COALESCE(parent_revision_id::text,''),created_at FROM studio.project_revisions WHERE organization_id=$1 AND project_id=$2 AND revision_id=$3", p.OrganizationID, id, selected).Scan(&parent, &created); e != nil {
		return OpenResult{}, e
	}
	out := OpenResult{Result: Result{ProjectID: id, RevisionID: selected, ManifestRef: ref, Manifest: m, Invalidated: []string{}}, ParentRevisionID: parent, CreatedAt: created.UTC()}
	if m.Category == "creative_video" {
		out.ProductionPhase, e = productionPhase(ctx, s.db, p.OrganizationID, id, selected)
		if e != nil {
			return OpenResult{}, e
		}
	}
	if e = s.currentOpenAccess(ctx, p, id, &out); e != nil {
		return OpenResult{}, e
	}
	return out, nil
}
func (s *Service) List(ctx context.Context, p Principal, r ListRequest) (ListResult, error) {
	out := ListResult{Items: []ListItem{}}
	deleted := r.Deleted != nil && *r.Deleted
	if !p.Valid() {
		return out, ErrForbidden
	}
	if r.Limit == 0 {
		r.Limit = 50
	}
	if r.Limit < 1 || r.Limit > 100 || (r.Cursor != "" && !ValidID(r.Cursor)) || (r.Category != "" && !tokenPattern.MatchString(r.Category)) {
		return out, ErrInvalid
	}
	if r.IncludeMusicUsesOf != "" {
		if !ValidID(r.IncludeMusicUsesOf) || deleted || (r.Category != "ai_short_drama" && r.Category != "creative_video") {
			return out, ErrInvalid
		}
		// Limit the number of content documents per request. The usual cursor
		// points to the last returned project, including projects without a match.
		r.Limit = min(r.Limit, 12)
	}
	rows, e := s.db.Query(ctx, `SELECT p.project_id::text,p.head_revision_id::text,p.name,p.category,p.status,p.created_at,r.created_at,m.role,p.owner_id=$2::uuid,p.lifecycle_version,COALESCE(r.manifest_json->'extensions'->>'studio.production_format',''),r.manifest_json->'extensions'->'studio.source_work' FROM studio.projects p JOIN studio.project_members m USING(organization_id,project_id) JOIN studio.project_revisions r ON r.organization_id=p.organization_id AND r.project_id=p.project_id AND r.revision_id=p.head_revision_id WHERE p.organization_id=$1 AND m.subject_id=$2 AND p.head_revision_id IS NOT NULL AND NOT p.creation_space AND p.deleted=$7 AND (NOT $7 OR CASE WHEN p.category='ai_short_drama' THEN m.role='owner' AND p.owner_id=$2::uuid ELSE $8 AND m.role IN ('owner','editor') END) AND ($3='' OR p.category=$3) AND ($4='' OR p.project_id>NULLIF($4,'')::uuid) AND (NOT $6 OR m.role IN ('owner','editor')) ORDER BY p.project_id LIMIT $5`, p.OrganizationID, p.SubjectID, r.Category, r.Cursor, r.Limit+1, r.RequireWrite, deleted, lifecycleAdmin(ctx, p))
	if e != nil {
		return out, e
	}
	defer rows.Close()
	for rows.Next() {
		var item ListItem
		var sourceWork []byte
		var member string
		if e = rows.Scan(&item.ProjectID, &item.HeadRevisionID, &item.Name, &item.Category, &item.Status, &item.CreatedAt, &item.UpdatedAt, &member, &item.IsOwner, &item.LifecycleVersion, &item.ProductionFormat, &sourceWork); e != nil {
			return out, e
		}
		if len(sourceWork) > 0 {
			var ref SourceWork
			if json.Unmarshal(sourceWork, &ref) == nil && ValidID(ref.ProjectID) && ValidID(ref.RevisionID) && workObject.MatchString(ref.Object) {
				item.SourceWork = &ref
			}
		}
		item.IsOwner = item.IsOwner && member == "owner"
		item.CanWrite = !deleted && (member == "owner" || member == "editor")
		item.CanDelete = canChangeLifecycle(item.Category, member, item.IsOwner, lifecycleAdmin(ctx, p))
		item.CreatedAt = item.CreatedAt.UTC()
		item.UpdatedAt = item.UpdatedAt.UTC()
		out.Items = append(out.Items, item)
	}
	if e = rows.Err(); e != nil {
		return out, e
	}
	if r.IncludeCreationGroups != nil && *r.IncludeCreationGroups {
		choices, err := s.db.Query(ctx, `SELECT group_id::text,name FROM studio.project_groups WHERE organization_id=$1 AND members->>($2::text)='creator' ORDER BY name,group_id`, p.OrganizationID, p.SubjectID)
		if err != nil {
			return ListResult{}, err
		}
		defer choices.Close()
		eligible := []CreationGroup{}
		for choices.Next() {
			var group CreationGroup
			if err = choices.Scan(&group.ID, &group.Name); err != nil {
				return ListResult{}, err
			}
			eligible = append(eligible, group)
		}
		if err = choices.Err(); err != nil {
			return ListResult{}, err
		}
		out.CreationGroups = &eligible
	}
	if len(out.Items) > r.Limit {
		out.Items = out.Items[:r.Limit]
		out.NextCursor = out.Items[len(out.Items)-1].ProjectID
	}
	if r.IncludeMusicUsesOf != "" {
		if err := s.listMusicUses(ctx, p, r.IncludeMusicUsesOf, out.Items); err != nil {
			return ListResult{}, err
		}
	}
	return out, nil
}
