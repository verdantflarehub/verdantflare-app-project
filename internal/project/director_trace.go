package project

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/verdantflarehub/verdantflare-app-project/internal/strictjson"
)

// One committed revision is one immutable page item. Clients report creative
// claims. Membership, time and revision come exclusively from Project.
const traceDir = "director-traces/v1/"

type directorBatch struct {
	Version string          `json:"version"`
	Events  []directorEvent `json:"events"`
}
type directorEvent struct {
	Shot    string `json:"shot"`
	Take    string `json:"take"`
	Step    string `json:"step"`
	Role    string `json:"role"`
	Plan    string `json:"plan_sha256"`
	Method  string `json:"method_sha256,omitempty"`
	Request string `json:"request_sha256,omitempty"`
	Task    string `json:"task_id,omitempty"`
	Outcome string `json:"outcome,omitempty"`
}
type TraceQuery struct {
	ProjectID string `json:"project_id"`
	Shot      string `json:"shot,omitempty"`
	Before    string `json:"before,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}

var (
	traceID      = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)
	traceRole    = regexp.MustCompile(`^(crew|director|craft)-[a-z][a-z-]{0,36}$`)
	traceHash    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	traceVersion = regexp.MustCompile(`^[0-9]{1,6}[.][0-9]{1,6}[.][0-9]{1,6}$`)
)

func (e directorEvent) valid() bool {
	if !traceID.MatchString(e.Shot) || !traceID.MatchString(e.Take) || !traceRole.MatchString(e.Role) || !traceHash.MatchString(e.Plan) ||
		e.Method != "" && !traceHash.MatchString(e.Method) {
		return false
	}
	switch e.Step {
	case "recommended", "consulted", "declined", "adopted", "basic":
		return e.Task == "" && e.Request == "" && e.Outcome == "" && (e.Step != "adopted" && e.Step != "declined" || e.Method != "") && (e.Step != "basic" || e.Method == "")
	case "submitted", "reviewed", "selected":
		if !traceID.MatchString(e.Task) || !traceHash.MatchString(e.Request) {
			return false
		}
		if e.Step == "reviewed" {
			return e.Outcome == "pass" || e.Outcome == "partial" || e.Outcome == "fail"
		}
		return e.Outcome == ""
	}
	return false
}

// Accept only fresh, literal inline evidence on the normal project.commit path.
// File references, snapshots, edit retries and arbitrary lookalike files cannot
// manufacture a recorded event. Replays use the existing commit idempotency.
func readDirectorBatch(old Manifest, r CommitRequest) (*directorBatch, error) {
	if r.Changes == nil || r.Changes.UpsertFiles == nil {
		return nil, nil
	}
	var batch *directorBatch
	for _, u := range *r.Changes.UpsertFiles {
		if !strings.HasPrefix(u.Path, traceDir) {
			continue
		}
		if batch != nil || u.Text == nil || u.Content != nil || u.Path != traceDir+r.CommitID+".json" {
			return nil, ErrInvalid
		}
		for _, f := range old.Files {
			if f.Path == u.Path || f.ID == u.ID && u.ID != "" {
				return nil, ErrInvalid
			}
		}
		batch = &directorBatch{}
		if strictjson.Decode(strings.NewReader(*u.Text), 16384, batch) != nil || !traceVersion.MatchString(batch.Version) || len(batch.Events) < 1 || len(batch.Events) > 32 {
			return nil, ErrInvalid
		}
		seen := map[directorEvent]bool{}
		for _, ev := range batch.Events {
			if !ev.valid() || seen[ev] {
				return nil, ErrInvalid
			}
			seen[ev] = true
		}
	}
	return batch, nil
}

type traceRow struct {
	Revision string        `json:"revision_id"`
	Commit   string        `json:"commit_id"`
	Time     time.Time     `json:"committed_at"`
	Report   directorBatch `json:"client_report"`
}

func (s *Service) DirectorTraces(ctx context.Context, p Principal, q TraceQuery) (any, error) {
	if q.Limit < 0 || q.Limit > 20 || q.Shot != "" && !traceID.MatchString(q.Shot) || q.Before != "" && !ValidID(q.Before) {
		return nil, ErrInvalid
	}
	if _, err := role(ctx, s.db, p, q.ProjectID); err != nil {
		return nil, err
	}
	if q.Limit == 0 {
		q.Limit = 10
	}
	// Check membership again in the data statement, including for revoked users.
	rows, err := s.db.Query(ctx, `SELECT c.revision_id::text,c.commit_id::text,c.updated_at,c.plan->'director_trace'
 FROM studio.project_commits c
 JOIN studio.projects p USING(organization_id,project_id)
 JOIN studio.project_members m USING(organization_id,project_id)
 WHERE c.organization_id=$1 AND c.project_id=$2 AND m.subject_id=$3 AND NOT p.deleted
 AND c.state='committed' AND c.plan ? 'director_trace'
 AND ($4='' OR c.revision_id < NULLIF($4,'')::uuid)
 AND ($5::text='' OR c.plan->'director_trace'->'events' @> jsonb_build_array(jsonb_build_object('shot',$5::text)))
 ORDER BY c.revision_id DESC LIMIT $6`, p.OrganizationID, q.ProjectID, p.SubjectID, q.Before, q.Shot, q.Limit+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]traceRow, 0, q.Limit)
	before := ""
	for rows.Next() {
		if len(result) == q.Limit {
			before = result[len(result)-1].Revision
			break
		}
		var item traceRow
		var raw []byte
		if err = rows.Scan(&item.Revision, &item.Commit, &item.Time, &raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &item.Report); err != nil {
			return nil, err
		}
		if q.Shot != "" {
			events := item.Report.Events
			item.Report.Events = nil
			for _, e := range events {
				if e.Shot == q.Shot {
					item.Report.Events = append(item.Report.Events, e)
				}
			}
		}
		result = append(result, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return map[string]any{"project_id": q.ProjectID, "records": result, "next_before": before, "evidence": "client_report_only"}, nil
}
