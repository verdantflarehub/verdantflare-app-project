package project

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/verdantflarehub/verdantflare-app-project/internal/coordination"
)

type CrewFile struct {
	FileID    string `json:"file_id"`
	VersionID string `json:"version_id"`
	Purpose   string `json:"purpose,omitempty"`
}
type CrewAssignment struct {
	ShotKeys    []string `json:"shot_keys,omitempty"`
	Stage       string   `json:"stage,omitempty"`
	Specialists []string `json:"specialists,omitempty"`
	EpisodeKey  string   `json:"episode_key,omitempty"`
	SceneKey    string   `json:"scene_key,omitempty"`

	LeaseSHA   string     `json:"lease_sha256"`
	Worker     string     `json:"worker_id"`
	Collector  string     `json:"collector_id"`
	Revision   string     `json:"input_revision_id"`
	Kind       string     `json:"kind"`
	Brief      string     `json:"brief"`
	TargetKind string     `json:"target_kind,omitempty"`
	TargetKey  string     `json:"target_key,omitempty"`
	Inputs     []CrewFile `json:"inputs"`
	Human      bool       `json:"human_required"`
	Budget     int64      `json:"execution_seconds"`
}
type CrewRequest struct {
	ExpectedRevision string          `json:"expected_revision_id,omitempty"`
	LeaseToken       string          `json:"lease_token,omitempty"`
	ProjectID        string          `json:"project_id"`
	TaskID           string          `json:"task_id"`
	Action           string          `json:"action"`
	Event            string          `json:"event_id,omitempty"`
	Generation       string          `json:"generation,omitempty"`
	Assignment       *CrewAssignment `json:"assignment,omitempty"`
	Submission       *CrewSubmission `json:"submission,omitempty"`
}
type CrewSubmission struct {
	Previous    string     `json:"previous_selection_event_id,omitempty"`
	ReviewProof string     `json:"review_proof,omitempty"`
	Kind        string     `json:"kind"`
	Note        string     `json:"note,omitempty"`
	File        *CrewFile  `json:"file,omitempty"`
	Inputs      []CrewFile `json:"inputs,omitempty"`
	Candidate   string     `json:"candidate_event_id,omitempty"`
	Service     string     `json:"service_id,omitempty"`
	Run         string     `json:"run_id,omitempty"`
	Timeout     int64      `json:"timeout_seconds,omitempty"`
	Verdict     string     `json:"verdict,omitempty"`
}
type crewExternalWait struct {
	Service  string    `json:"service_id,omitempty"`
	Run      string    `json:"run_id"`
	Since    time.Time `json:"since"`
	Deadline time.Time `json:"deadline"`
}
type CrewState struct {
	SelectionEvent       string            `json:"selection_event_id,omitempty"`
	Selection            *CrewSelection    `json:"selection,omitempty"`
	Wait                 *crewExternalWait `json:"external_wait,omitempty"`
	WaitAtCheckpointMS   int64             `json:"external_wait_ms_at_checkpoint,omitempty"`
	Assignment           CrewAssignment    `json:"assignment"`
	Generation           string            `json:"generation"`
	Phase                string            `json:"phase"`
	Started              time.Time         `json:"started_at,omitempty"`
	RemainingMS          int64             `json:"remaining_ms"`
	ActiveAtCheckpointMS *int64            `json:"active_ms_at_checkpoint,omitempty"`
	Candidate            string            `json:"candidate_event_id,omitempty"`
	QC                   string            `json:"qc_event_id,omitempty"`
	Selected             string            `json:"selected_event_id,omitempty"`
}
type crewRun struct {
	Collector string    `json:"collector_id"`
	Deadline  time.Time `json:"deadline"`
}
type crewReceipt struct {
	Selection      *CrewSelection `json:"selection,omitempty"`
	OutputRevision string         `json:"output_revision_id,omitempty"`
	Generation     string         `json:"generation"`
	Event          string         `json:"event_id,omitempty"`
	Phase          string         `json:"phase"`
	Run            *crewRun       `json:"run,omitempty"`
}

func (st CrewState) remaining(now time.Time) int64 {
	if st.Phase == "working" {
		return max(0, st.RemainingMS-max(0, now.Sub(st.Started).Milliseconds()))
	}
	return st.RemainingMS
}

// ActiveAtCheckpointMS and RemainingMS refer to the start of the current
// working interval, or the point at which the clock last stopped.
func (st CrewState) activeMS(now time.Time) int64 {
	return *st.ActiveAtCheckpointMS + st.RemainingMS - st.remaining(now)
}

func (st CrewState) externalWaitMS(now time.Time) int64 {
	if st.Wait == nil {
		return st.WaitAtCheckpointMS
	}
	return st.WaitAtCheckpointMS + max(0, now.Sub(st.Wait.Since).Milliseconds())
}
func (st *CrewState) checkpoint(now time.Time) {
	st.WaitAtCheckpointMS = st.externalWaitMS(now)
	st.Wait = nil
	active := st.activeMS(now)
	st.ActiveAtCheckpointMS = &active
	st.RemainingMS = st.remaining(now)
	st.Started = time.Time{}
}

// Older states stored only the balance for their current assignment. Recover
// completed generations from their immutable transition timestamps. The old
// cancel operation ended an interval under a fresh generation ID.
func restoreCrewClock(ctx context.Context, tx pgx.Tx, key []any, st *CrewState) error {
	const query = `WITH transitions AS (
		SELECT generation, action, created_at, payload,
		       lead(created_at) OVER (ORDER BY created_at,event_id) AS next_at
		FROM studio.project_crew_events
		WHERE organization_id=$1 AND project_id=$2 AND task_id=$3
		  AND action IN ('dispatch','reassign','claim','resume','pause','select','cancel')
	), prior_generations AS (
		SELECT generation,
		       max((payload->'assignment'->>'execution_seconds')::bigint) * 1000 AS budget,
		       sum(floor(1000 * extract(epoch FROM next_at-created_at)))
		           FILTER (WHERE action IN ('claim','resume')) AS worked
		FROM transitions WHERE generation <> $4 GROUP BY generation
	) SELECT coalesce(sum(least(budget,coalesce(worked,0)))
	                  FILTER (WHERE budget IS NOT NULL),0)::bigint FROM prior_generations`
	var active int64
	if err := tx.QueryRow(ctx, query, append(key, st.Generation)...).Scan(&active); err != nil {
		return err
	}
	if st.Phase != "cancelled" {
		active += st.Assignment.Budget*1000 - st.RemainingMS
	}
	// Keep Started fixed. Re-reading a running legacy state must yield the same deadline.
	st.ActiveAtCheckpointMS = &active
	st.RemainingMS = max(0, st.Assignment.Budget*1000-active)
	return nil
}

func crewRefs(files []CrewFile, m Manifest) bool {
	return crewFileVersions(m).contains(files)
}

type crewVersions map[string]string

func crewFileVersions(m Manifest) crewVersions {
	versions := make(map[string]string, len(m.Files))
	for _, f := range m.Files {
		versions[f.ID] = f.Content.VersionID
	}
	return versions
}
func (versions crewVersions) contains(files []CrewFile) bool {
	for _, f := range files {
		if !ValidID(f.FileID) || !ValidID(f.VersionID) || versions[f.FileID] != f.VersionID {
			return false
		}
	}
	return true
}

// A candidate can enter the manifest after dispatch. Only carry a shot
// across revisions with explicit coordinates and unchanged pinned inputs.
func (a CrewAssignment) matchesProductionHead(head string, versions crewVersions) bool {
	if a.Kind != "crew" || !a.shotJob() || a.TargetKey == "" || head == "" {
		return false
	}
	if a.Revision != head && (a.EpisodeKey == "" || a.SceneKey == "" || len(a.Inputs) == 0) {
		return false
	}
	return versions.contains(a.Inputs)
}

func crewMember(ctx context.Context, tx pgx.Tx, p Principal, project, subject string) (string, error) {
	var value string
	err := tx.QueryRow(ctx, "SELECT role FROM studio.project_members WHERE organization_id=$1 AND project_id=$2 AND subject_id=$3 FOR SHARE", p.OrganizationID, project, subject).Scan(&value)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrForbidden
	}
	return value, err
}
func crewDirector(role string) bool { return role == "editor" || role == "owner" }
func (r CrewRequest) dashboardDecision(p Principal) bool {
	return p.ReviewOrigin == "human_interactive" && ValidID(r.ExpectedRevision) &&
		(r.Action == "select" || r.Action == "revise" || r.Action == "restore_shots") && r.Assignment == nil && r.LeaseToken == "" &&
		r.Submission != nil && ValidID(r.Submission.Candidate) && r.Submission.valid(r.Action)
}
func (s *Service) CrewTask(ctx context.Context, p Principal, r CrewRequest) (any, error) {
	if (r.Action == "revise" || r.Action == "restore_shots" || r.ExpectedRevision != "") && !r.dashboardDecision(p) {
		return nil, ErrForbidden
	}
	if (r.Action == "dispatch" || r.Action == "reassign") != (r.Assignment != nil) || (r.Action == "submit" || r.Action == "select" || r.Action == "revise" || r.Action == "restore_shots" || r.Action == "recover") != (r.Submission != nil) {
		return nil, ErrInvalid
	}
	if r.Submission != nil && !r.Submission.valid(r.Action) {
		return nil, ErrInvalid
	}
	if !p.Valid() || !ValidID(r.ProjectID) || !ValidID(r.TaskID) || r.Action != "status" && !ValidID(r.Event) {
		return nil, ErrInvalid
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(context.Background())
	var head string
	err = tx.QueryRow(ctx, "SELECT head_revision_id::text FROM studio.projects WHERE organization_id=$1 AND project_id=$2 AND NOT deleted FOR SHARE", p.OrganizationID, r.ProjectID).Scan(&head)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrForbidden
	}
	if err != nil {
		return nil, err
	}
	if err = advisory(ctx, tx, "crew:"+p.OrganizationID+":"+r.ProjectID+":"+r.TaskID); err != nil {
		return nil, err
	}
	// Read after the range lock: another task may just have superseded this one.
	if r.Action == "select" || r.Action == "restore_shots" || r.Action == "cancel" || r.Action == "reassign" {
		if err = advisory(ctx, tx, "crew-range:"+p.OrganizationID+":"+r.ProjectID); err != nil {
			return nil, err
		}
	}
	role, err := crewMember(ctx, tx, p, r.ProjectID, p.SubjectID)
	if err != nil {
		return nil, err
	}
	key := []any{p.OrganizationID, r.ProjectID, r.TaskID}
	const scope = "organization_id=$1 AND project_id=$2 AND task_id=$3"
	var st CrewState
	err = tx.QueryRow(ctx, "SELECT state FROM studio.project_crew_tasks WHERE "+scope, key...).Scan(&st)
	fresh := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !fresh {
		return nil, err
	}
	var now time.Time
	if err = tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); err != nil {
		return nil, err
	}
	workerOperation := r.Action == "claim" || r.Action == "submit" || r.Action == "pause" || r.Action == "status" && !crewDirector(role)
	if workerOperation {
		if fresh || role != "reader" || p.SubjectID != st.Assignment.Worker || !crewLeaseValid(r.LeaseToken, st.Assignment.LeaseSHA) {
			return nil, ErrForbidden
		}
	} else if r.LeaseToken != "" {
		return nil, ErrInvalid
	}
	r.LeaseToken = "" // Never persist credentials or echo them in receipts.
	if !fresh && st.ActiveAtCheckpointMS == nil {
		if err := restoreCrewClock(ctx, tx, key, &st); err != nil {
			return nil, err
		}
	}
	if (r.Action == "status" || r.Action == "select") && st.Phase == "selected" && st.SelectionEvent == "" {
		if err = tx.QueryRow(ctx, "SELECT event_id::text FROM studio.project_crew_events WHERE "+scope+" AND generation=$4 AND action='select' AND payload#>>'{submission,candidate_event_id}'=$5 ORDER BY created_at DESC,event_id DESC LIMIT 1", append(key, st.Generation, st.Selected)...).Scan(&st.SelectionEvent); err != nil {
			return nil, err
		}
	}
	if r.Action == "status" {
		if fresh || !crewDirector(role) && (role != "reader" || p.SubjectID != st.Assignment.Worker) {
			return nil, ErrForbidden
		}
		if !crewDirector(role) {
			// Reply references and the human decision maker are director-only audit data.
			st.Selection = nil
		}
		events := []json.RawMessage{}
		// Dispatch events keep the input snapshot even after reassignment replaces state.
		rows, e := tx.Query(ctx, `SELECT jsonb_build_object(
			'event_id',event_id,'generation',generation,'action',action,
			'submission',payload->'submission','receipt',CASE WHEN $4 THEN receipt ELSE receipt - 'selection' END,'created_at',created_at)
			|| CASE WHEN $4 AND action IN ('dispatch','reassign') THEN jsonb_build_object(
				'input_revision_id',payload#>'{assignment,input_revision_id}',
				'inputs',payload#>'{assignment,inputs}',
				'execution_seconds',payload#>'{assignment,execution_seconds}')
				|| jsonb_strip_nulls(jsonb_build_object(
					'target_kind', payload#>'{assignment,target_kind}',
					'target_key', payload#>'{assignment,target_key}',
					'episode_key', payload#>'{assignment,episode_key}',
					'scene_key', payload#>'{assignment,scene_key}',
					'shot_keys', payload#>'{assignment,shot_keys}'))
			   ELSE '{}'::jsonb END
			FROM studio.project_crew_events WHERE `+scope+`
			AND ($4 OR generation=$5) ORDER BY created_at,event_id`,
			append(key, crewDirector(role), st.Generation)...)
		if e != nil {
			return nil, e
		}
		defer rows.Close()
		for rows.Next() {
			var b json.RawMessage
			if e = rows.Scan(&b); e != nil {
				return nil, e
			}
			events = append(events, b)
		}
		if e = rows.Err(); e != nil {
			return nil, e
		}
		return map[string]any{"state": st, "active_ms": st.activeMS(now), "external_wait_ms": st.externalWaitMS(now), "remaining_ms": st.remaining(now), "timed_out": (st.Phase == "working" || st.Phase == "assigned" || st.Phase == "waiting_human") && st.remaining(now) == 0, "events": events}, nil
	}
	if (r.ExpectedRevision != "" || r.Action == "select") && !crewDirector(role) {
		return nil, ErrForbidden
	}
	hash := coordination.Fingerprint(r)
	var prev crewReceipt
	var actor, digest string
	err = tx.QueryRow(ctx, "SELECT actor::text,request_hash,receipt FROM studio.project_crew_events WHERE "+scope+" AND event_id=$4", append(key, r.Event)...).Scan(&actor, &digest, &prev)
	if err == nil {
		if actor != p.SubjectID || digest != hash {
			return nil, ErrIdempotency
		}
		return prev, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if r.ExpectedRevision != "" && r.ExpectedRevision != head {
		return nil, ErrConflict
	}
	if fresh && r.Action != "dispatch" {
		return nil, ErrForbidden
	}
	if r.Action != "recover" && r.Generation != st.Generation {
		return nil, ErrConflict
	}
	isRange := st.Assignment.TargetKind == "shot_range"
	if isRange {
		if st.Phase == "selected" && r.Action != "restore_shots" && r.Action != "recover" {
			return nil, ErrConflict
		}
		if (r.Action == "select" || r.Action == "restore_shots") && !r.dashboardDecision(p) {
			return nil, ErrForbidden
		}
	}
	result := crewReceipt{Event: r.Event}
	switch r.Action {
	case "dispatch", "reassign":
		if !crewDirector(role) {
			return nil, ErrForbidden
		}
		if fresh != (r.Action == "dispatch") {
			return nil, ErrConflict
		}
		a := r.Assignment
		if a == nil || !a.validProductionScope() || !validCrewDigest(a.LeaseSHA) || r.Submission != nil || !ValidID(a.Worker) || !ValidID(a.Collector) || a.Collector == a.Worker || a.Revision != head || a.Kind != "crew" && a.Kind != "craft" || a.Brief == "" || len(a.Brief) > 16000 || a.Budget < 1 || a.Budget > 604800 || len(a.Inputs) > 128 || len(a.TargetKey) > 80 || (a.TargetKind == "") != (a.TargetKey == "") || a.TargetKind != "" && !a.shotJob() && a.TargetKind != "scene" && a.TargetKind != "edit" {
			return nil, ErrInvalid
		}
		if !fresh {
			var reused bool
			if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM studio.project_crew_events WHERE "+scope+" AND action IN ('dispatch','reassign') AND payload->'assignment'->>'lease_sha256'=$4)", append(key, a.LeaseSHA)...).Scan(&reused); err != nil {
				return nil, err
			}
			if reused || st.Assignment.Human && !a.Human {
				return nil, ErrConflict
			}
		}
		for _, subject := range []string{a.Worker, a.Collector} {
			rr, e := crewMember(ctx, tx, p, r.ProjectID, subject)
			if e != nil {
				return nil, e
			}
			if rr != "reader" {
				return nil, ErrForbidden
			}
		}
		seen := map[string]bool{}
		for _, f := range a.Inputs {
			if f.Purpose == "" || seen[f.FileID] {
				return nil, ErrInvalid
			}
			seen[f.FileID] = true
		}
		var active int64
		if !fresh {
			active = st.activeMS(now)
		}
		st = CrewState{Assignment: *a, Generation: newID(), Phase: "assigned", WaitAtCheckpointMS: st.externalWaitMS(now), ActiveAtCheckpointMS: &active, RemainingMS: max(0, a.Budget*1000-active)}
	case "cancel", "resume", "select", "revise", "restore_shots":
		if !crewDirector(role) {
			return nil, ErrForbidden
		}
		switch r.Action {
		case "restore_shots":
			if !isRange || st.Phase != "selected" || st.Selected != r.Submission.Candidate || st.SelectionEvent != r.Submission.Previous {
				return nil, ErrConflict
			}
			st.Selected, st.SelectionEvent, st.Selection, st.Phase = "", "", nil, "waiting_human"
		case "cancel":
			st.checkpoint(now)
			st.Generation = newID()
			st.Phase = "cancelled"
			st.Candidate = ""
			st.QC = ""
			st.Selected = ""
			st.SelectionEvent, st.Selection = "", nil
		case "resume":
			if st.Phase != "waiting_human" || st.RemainingMS == 0 {
				return nil, ErrConflict
			}
			st.Started = now
			st.Phase = "working"
		case "select", "revise":
			if r.ExpectedRevision != "" && (st.Assignment.Kind != "crew" || !st.Assignment.shotJob() || st.remaining(now) == 0) {
				return nil, ErrConflict
			}
			if r.Action == "revise" && (st.Candidate != r.Submission.Candidate || st.QC == "") {
				return nil, ErrConflict
			}
			if st.Phase != "working" && st.Phase != "waiting_human" && !(r.Action == "select" && st.Phase == "selected") {
				return nil, ErrConflict
			}
			if isRange && r.Action == "select" {
				if err := replaceCrewRange(ctx, tx, p, r, st.Assignment, hash); err != nil {
					return nil, err
				}
			} else if r.Submission.Previous != st.SelectionEvent {
				return nil, ErrConflict
			}
			if st.Candidate == r.Submission.Candidate && st.QC == "" {
				return nil, ErrConflict
			}
			if st.Assignment.Human && p.ReviewOrigin != "human_interactive" && r.Submission.ReviewProof == "" {
				return nil, ErrForbidden
			}
			selection, e := s.crewSelection(ctx, tx, p, r, st, head, now)
			if e != nil {
				return nil, e
			}
			if r.Action == "revise" {
				st.checkpoint(now)
				st.QC, st.Candidate, st.Selected = "", "", ""
				st.Phase, st.Started = "working", now
				break
			}
			// Keep the legacy candidate fields aligned with the selected file.
			st.Candidate, st.Selected, st.QC = selection.Candidate, selection.Candidate, selection.QC
			st.SelectionEvent, st.Selection = r.Event, selection
			result.Selection = selection
			// Only the request fingerprint and verified references survive the transaction.
			submission := *r.Submission
			submission.ReviewProof = ""
			r.Submission = &submission
			st.checkpoint(now)
			st.Phase = "selected"
		}
	case "claim", "submit", "pause":
		if role != "reader" || p.SubjectID != st.Assignment.Worker {
			return nil, ErrForbidden
		}
		switch r.Action {
		case "claim":
			if (st.Phase != "assigned" && st.Phase != "waiting_external") || st.RemainingMS == 0 {
				return nil, ErrConflict
			}
			st.checkpoint(now)
			st.Started = now
			st.Phase = "working"
		default:
			if st.Phase != "working" || st.remaining(now) == 0 {
				return nil, ErrConflict
			}
			if r.Action == "pause" {
				st.checkpoint(now)
				st.Phase = "waiting_human"
				break
			}
			x := r.Submission
			if x == nil || len(x.Note) > 16000 {
				return nil, ErrInvalid
			}
			registeredRun := func(x *CrewSubmission) (crewRun, error) {
				var run crewRun
				err := tx.QueryRow(ctx, "SELECT receipt->'run' FROM studio.project_crew_events WHERE "+scope+" AND generation=$4 AND receipt ? 'run' AND payload->'submission'->>'run_id'=$5 AND coalesce(payload->'submission'->>'service_id','')=$6", append(key, st.Generation, x.Run, x.Service)...).Scan(&run)
				if errors.Is(err, pgx.ErrNoRows) {
					return run, ErrForbidden
				}
				if err == nil && !now.Before(run.Deadline) {
					return run, ErrConflict
				}
				return run, err
			}
			switch x.Kind {
			case "wait_external":
				run, err := registeredRun(x)
				if err != nil {
					return nil, err
				}
				st.checkpoint(now)
				st.Phase = "waiting_external"
				st.Wait = &crewExternalWait{Service: x.Service, Run: x.Run, Since: now, Deadline: run.Deadline}
			case "progress":
				if x.Note == "" {
					return nil, ErrInvalid
				}
			case "opinion":
				if st.Assignment.Kind != "craft" || x.Note == "" {
					return nil, ErrForbidden
				}
			case "candidate":
				if isRange && (x.Service != "video" || x.Run == "") {
					return nil, ErrInvalid
				}
				if x.Run == "" {
					var hasRun bool
					if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM studio.project_crew_events WHERE "+scope+" AND generation=$4 AND receipt ? 'run')", append(key, st.Generation)...).Scan(&hasRun); err != nil {
						return nil, err
					}
					if hasRun {
						return nil, ErrInvalid
					}
				}
				if x.Run != "" {
					if _, err := registeredRun(x); err != nil {
						return nil, err
					}
				}
				if st.Assignment.Kind != "crew" || x.File == nil {
					return nil, ErrForbidden
				}
				if (len(x.Inputs) > 0 || len(st.Assignment.Inputs) > 0) && coordination.Fingerprint(x.Inputs) != coordination.Fingerprint(st.Assignment.Inputs) {
					return nil, ErrConflict
				}
				m, _, e := revision(ctx, tx, p.OrganizationID, r.ProjectID, head)
				if e != nil {
					return nil, e
				}
				if !crewRefs([]CrewFile{*x.File}, m) {
					return nil, ErrConflict
				}
				if st.Assignment.videoDelivery(x) {
					if err := s.checkCrewVideo(ctx, tx, p, r, st.Assignment, m, head, x); err != nil {
						return nil, err
					}
					if err := checkNewCrewDelivery(ctx, tx, p, r, true); err != nil {
						return nil, err
					}
				}
				result.OutputRevision = head
				st.Candidate = r.Event
				st.QC = ""
			case "qc":
				if st.Candidate == "" || x.Candidate != st.Candidate || x.Note == "" || x.Verdict != "pass" && x.Verdict != "revise" {
					return nil, ErrInvalid
				}
				st.QC = ""
				if x.Verdict == "pass" {
					st.QC = r.Event
				}
			case "run":
				if x.Run == "" || x.Timeout < 1 || x.Timeout > 604800 {
					return nil, ErrInvalid
				}
				var exists bool
				if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM studio.project_crew_events WHERE "+scope+" AND generation=$4 AND receipt ? 'run' AND payload->'submission'->>'run_id'=$5 AND coalesce(payload->'submission'->>'service_id','')=$6)", append(key, st.Generation, x.Run, x.Service)...).Scan(&exists); err != nil {
					return nil, err
				}
				if exists {
					return nil, ErrConflict
				}
				result.Run = &crewRun{Collector: st.Assignment.Collector, Deadline: now.Add(time.Duration(x.Timeout) * time.Second)}
			default:
				return nil, ErrInvalid
			}
		}
	case "recover":
		x := r.Submission
		if role != "reader" || !ValidID(r.Generation) || x == nil || x.Run == "" || x.File == nil {
			return nil, ErrForbidden
		}
		var run crewRun
		err = tx.QueryRow(ctx, "SELECT receipt->'run' FROM studio.project_crew_events WHERE "+scope+" AND generation=$4 AND receipt ? 'run' AND payload->'submission'->>'run_id'=$5 AND coalesce(payload->'submission'->>'service_id','')=$6", append(key, r.Generation, x.Run, x.Service)...).Scan(&run)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrForbidden
		}
		if err != nil {
			return nil, err
		}
		if run.Collector != p.SubjectID {
			return nil, ErrForbidden
		}
		if r.Generation == st.Generation && st.Phase != "cancelled" && st.remaining(now) > 0 && now.Before(run.Deadline) {
			return nil, ErrConflict
		}
		m, _, e := revision(ctx, tx, p.OrganizationID, r.ProjectID, head)
		if e != nil {
			return nil, e
		}
		if !crewRefs([]CrewFile{*x.File}, m) {
			return nil, ErrInvalid
		}
		// The task may now have a different target, input revision and worker.
		// Scope the late delivery to its immutable dispatch, never to current state.
		video := false
		if x.Service == "video" || x.Service == "video-mcp" {
			var original CrewAssignment
			err = tx.QueryRow(ctx, "SELECT payload->'assignment' FROM studio.project_crew_events WHERE "+scope+
				" AND generation=$4 AND action IN ('dispatch','reassign')", append(key, r.Generation)...).Scan(&original)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, ErrConflict
			}
			if err != nil {
				return nil, err
			}
			video = original.videoDelivery(x)
			if video {
				if err := s.checkCrewVideo(ctx, tx, p, r, original, m, head, x); err != nil {
					return nil, err
				}
			}
		}
		if err := checkNewCrewDelivery(ctx, tx, p, r, video); err != nil {
			return nil, err
		}
		result.Generation = r.Generation
		result.OutputRevision = head
		result.Phase = "recovered"
	default:
		return nil, ErrInvalid
	}
	if r.Action != "recover" {
		// Waiting for a human stops the clock even when the input was superseded.
		if r.Action != "cancel" && r.Action != "pause" && r.Action != "restore_shots" {
			m, _, e := revision(ctx, tx, p.OrganizationID, r.ProjectID, head)
			if e != nil {
				return nil, e
			}
			var check crewInputCheck
			current, e := check.current(s, ctx, tx, p, st.Assignment, head, m)
			if e != nil {
				return nil, e
			}
			if !current || !crewRefs(st.Assignment.Inputs, m) {
				return nil, ErrConflict
			}
		}
		result.Generation = st.Generation
		result.Phase = st.Phase
		_, err = tx.Exec(ctx, "INSERT INTO studio.project_crew_tasks VALUES($1,$2,$3,$4) ON CONFLICT(organization_id,project_id,task_id) DO UPDATE SET state=excluded.state", append(key, st)...)
		if err != nil {
			return nil, err
		}
	}
	_, err = tx.Exec(ctx, "INSERT INTO studio.project_crew_events(organization_id,project_id,task_id,event_id,generation,actor,action,request_hash,payload,receipt) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)", append(key, r.Event, result.Generation, p.SubjectID, r.Action, hash, r, result)...)
	if err != nil {
		return nil, err
	}
	return result, tx.Commit(ctx)
}

// The task lock serializes duplicate detection and event insertion. An exact
// retry has already returned the immutable receipt before reaching this point.
func checkNewCrewDelivery(ctx context.Context, tx pgx.Tx, p Principal, r CrewRequest, video bool) error {
	x := r.Submission
	var attached bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM studio.project_crew_events
		WHERE organization_id=$1 AND project_id=$2 AND task_id=$3 AND generation=$4
		AND (action='recover' OR ($9 AND action='submit' AND payload#>>'{submission,kind}'='candidate'))
		AND payload#>>'{submission,run_id}'=$5
		AND coalesce(payload#>>'{submission,service_id}','')=$6
		AND ($9 OR payload#>>'{submission,file,file_id}'=$7)
		AND payload#>>'{submission,file,version_id}'=$8
	)`, p.OrganizationID, r.ProjectID, r.TaskID, r.Generation, x.Run, x.Service, x.File.FileID, x.File.VersionID, video).Scan(&attached)
	if err != nil {
		return err
	}
	if attached {
		return ErrConflict
	}
	return nil
}

func (x CrewSubmission) valid(action string) bool {
	if x.Service != "" {
		if !tokenPattern.MatchString(x.Service) || !validText(x.Run) {
			return false
		}
	} else if x.Run != "" && !ValidID(x.Run) {
		return false
	}
	if len(x.Note) > 16000 {
		return false
	}
	// Consume only fields belonging to this operation. Reject unconsumed data
	// rather than retaining apparent candidates or approvals as event metadata.
	y := x
	switch action {
	case "recover":
		if x.Kind != "result" {
			return false
		}
		y.Service, y.Run = "", ""
		y.File = nil
		y.Note = ""
	case "restore_shots":
		if x.Kind != "restore" || !ValidID(x.Candidate) || !ValidID(x.Previous) {
			return false
		}
		y.Candidate, y.Previous = "", ""
	case "revise":
		if x.Kind != "revision" || strings.TrimSpace(x.Note) == "" {
			return false
		}
		y.Candidate, y.Note = "", ""
	case "select":
		y.Previous, y.ReviewProof = "", ""
		if x.Kind != "selection" || !ValidID(x.Candidate) || (x.Previous != "" && !ValidID(x.Previous)) || len(x.ReviewProof) > 8192 || x.ReviewProof != "" && x.Note != "" {
			return false
		}
		y.Candidate = ""
		y.Note = ""
	case "submit":
		switch x.Kind {
		case "progress", "opinion":
			y.Note = ""
		case "run":
			y.Service, y.Run = "", ""
			y.Timeout = 0
		case "wait_external":
			if x.Run == "" {
				return false
			}
			y.Service, y.Run = "", ""
		case "candidate":
			y.File = nil
			y.Inputs = nil
			y.Service, y.Run = "", ""
		case "qc":
			y.Note = ""
			y.Candidate = ""
			y.Verdict = ""
		default:
			return false
		}
	default:
		return false
	}
	return y.Previous == "" && y.ReviewProof == "" && y.Note == "" && y.File == nil && len(y.Inputs) == 0 && y.Candidate == "" && y.Service == "" && y.Run == "" && y.Timeout == 0 && y.Verdict == ""
}

func validCrewDigest(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == sha256.Size && hex.EncodeToString(b) == s
}
func crewLeaseValid(token, digest string) bool {
	if !validCrewDigest(token) {
		return false
	}
	sum := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(digest)) == 1
}

func (a CrewAssignment) validProductionScope() bool {
	if a.TargetKind == "shot_range" {
		if !a.validRange() {
			return false
		}
	} else if a.ShotKeys != nil {
		return false
	}
	if len(a.Specialists) > 8 || len(a.EpisodeKey) > 64 || len(a.SceneKey) > 64 {
		return false
	}
	if a.SceneKey != "" && (a.EpisodeKey == "" || !a.shotJob()) {
		return false
	}
	if a.EpisodeKey != "" && (!a.shotJob() && a.TargetKind != "scene") {
		return false
	}
	switch a.Stage {
	case "", "script", "preparation", "storyboard", "shooting", "quality", "editing", "delivery":
	default:
		return false
	}
	seen := map[string]bool{}
	for _, v := range a.Specialists {
		if seen[v] {
			return false
		}
		seen[v] = true
		switch v {
		case "story", "character", "costume", "props", "set", "lighting", "camera", "acting", "movement", "dialogue", "continuity", "storyboard", "shot", "sound", "editing", "style", "review", "director", "music":
		default:
			return false
		}
	}
	return true
}
