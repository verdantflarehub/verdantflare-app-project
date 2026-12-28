package project

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/verdantflarehub/verdantflare-app-project/internal/strictjson"
)

// CrewSelection pins the evidence in the original immutable decision receipt.
// Selected in CrewState still names a candidate, not this decision.
type CrewSelection struct {
	Event        string   `json:"selection_event_id"`
	Previous     string   `json:"previous_selection_event_id,omitempty"`
	Candidate    string   `json:"candidate_event_id"`
	QC           string   `json:"qc_event_id"`
	File         CrewFile `json:"file"`
	Revision     string   `json:"output_revision_id"`
	Recorder     string   `json:"recorder_id"`
	Decider      string   `json:"decider_id"`
	Origin       string   `json:"origin"`
	Conversation string   `json:"conversation_id,omitempty"`
	Presentation string   `json:"presentation_id,omitempty"`
	Reply        string   `json:"reply_id,omitempty"`
	ReplyDigest  string   `json:"reply_sha256,omitempty"`
}

type crewReview struct {
	Organization string `json:"organization_id"`
	Project      string `json:"project_id"`
	Task         string `json:"task_id"`
	Generation   string `json:"generation"`
	Event        string `json:"selection_event_id"`
	Previous     string `json:"previous_selection_event_id,omitempty"`
	Candidate    string `json:"candidate_event_id"`
	QC           string `json:"qc_event_id"`
	File         string `json:"file_id"`
	Version      string `json:"version_id"`
	Recorder     string `json:"recorder_id"`
	Decider      string `json:"decider_id"`
	Conversation string `json:"conversation_id"`
	Presentation string `json:"presentation_id"`
	Reply        string `json:"reply_id"`
	ReplyDigest  string `json:"reply_sha256"`
	Expires      int64  `json:"expires_at"`
}

// ConfigureCrewReview runs before serving requests. The host's signing key
// never enters Project. Absence disables delegated decisions only.
func (s *Service) ConfigureCrewReview(encoded string) error {
	s.crewReviewKey = nil
	if encoded == "" {
		return nil
	}
	key, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return errors.New("invalid crew review public key")
	}
	s.crewReviewKey = key
	return nil
}

const crewReviewPrefix = "project.crew.select.v1:"

func (s *Service) verifyCrewReview(proof string, p Principal, r CrewRequest, sel *CrewSelection, now time.Time) error {
	body, signature, ok := strings.Cut(proof, ".")
	if !ok || len(s.crewReviewKey) != ed25519.PublicKeySize {
		return ErrForbidden
	}
	enc := base64.RawURLEncoding.Strict()
	sig, err := enc.DecodeString(signature)
	if err != nil || !ed25519.Verify(s.crewReviewKey, []byte(crewReviewPrefix+body), sig) {
		return ErrForbidden
	}
	raw, err := enc.DecodeString(body)
	var v crewReview
	if err != nil || strictjson.Decode(bytes.NewReader(raw), 6144, &v) != nil ||
		v.Organization != p.OrganizationID || v.Project != r.ProjectID || v.Task != r.TaskID ||
		v.Generation != r.Generation || v.Event != r.Event || v.Previous != sel.Previous ||
		v.Candidate != sel.Candidate || v.QC != sel.QC || v.File != sel.File.FileID || v.Version != sel.File.VersionID ||
		v.Recorder != p.SubjectID || !ValidID(v.Decider) || v.Expires <= now.Unix() ||
		!validCrewDigest(v.ReplyDigest) || v.Reply == v.Presentation {
		return ErrForbidden
	}
	for _, ref := range []string{v.Conversation, v.Presentation, v.Reply} {
		if !validText(ref) || len(ref) > 256 || strings.TrimSpace(ref) != ref {
			return ErrForbidden
		}
	}
	sel.Origin = "verified_reply"
	sel.Decider, sel.Conversation, sel.Presentation, sel.Reply, sel.ReplyDigest = v.Decider, v.Conversation, v.Presentation, v.Reply, v.ReplyDigest
	return nil
}

func (s *Service) crewSelection(ctx context.Context, tx pgx.Tx, p Principal, r CrewRequest, st CrewState, head string, now time.Time) (*CrewSelection, error) {
	// A later submission must not invalidate an unrelated candidate. A later
	// negative QC or a director's revision of this candidate does invalidate it.
	const query = `SELECT c.payload,c.receipt,review.event_id::text,review.verdict
 FROM studio.project_crew_events c
 CROSS JOIN LATERAL (
 SELECT q.event_id,q.payload#>>'{submission,verdict}' AS verdict
 FROM studio.project_crew_events q
 WHERE q.organization_id=c.organization_id AND q.project_id=c.project_id AND q.task_id=c.task_id
 AND q.generation=c.generation AND q.payload#>>'{submission,candidate_event_id}'=c.event_id::text
 AND (q.action='revise' OR (q.action='submit' AND q.payload#>>'{submission,kind}'='qc'))
 ORDER BY q.created_at DESC,q.event_id DESC LIMIT 1
 ) review
 WHERE c.organization_id=$1 AND c.project_id=$2 AND c.task_id=$3 AND c.generation=$4 AND c.event_id=$5
 AND c.action='submit' AND c.payload#>>'{submission,kind}'='candidate'`
	var source CrewRequest
	var receipt crewReceipt
	var qc string
	var verdict *string
	err := tx.QueryRow(ctx, query, p.OrganizationID, r.ProjectID, r.TaskID, st.Generation, r.Submission.Candidate).Scan(&source, &receipt, &qc, &verdict)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrConflict
	}
	if err != nil {
		return nil, err
	}
	if verdict == nil || *verdict != "pass" || source.Submission == nil || source.Submission.File == nil {
		return nil, ErrConflict
	}
	m, _, err := revision(ctx, tx, p.OrganizationID, r.ProjectID, head)
	if err != nil {
		return nil, err
	}
	versions := crewFileVersions(m)
	file := *source.Submission.File
	if !versions.contains([]CrewFile{file}) || (r.ExpectedRevision != "" && !st.Assignment.matchesProductionHead(head, versions)) {
		return nil, ErrConflict
	}
	if st.Assignment.videoDelivery(source.Submission) {
		if err := s.checkCrewVideo(ctx, tx, p, r, st.Assignment, m, head, source.Submission); err != nil {
			return nil, err
		}
	}
	rev := receipt.OutputRevision
	if rev == "" {
		rev = head
	} // legacy receipts: the same version was just verified above.
	sel := &CrewSelection{Event: r.Event, Previous: r.Submission.Previous, Candidate: r.Submission.Candidate, QC: qc, File: file, Revision: rev, Recorder: p.SubjectID, Decider: p.SubjectID, Origin: "agent"}
	if p.ReviewOrigin == "human_interactive" {
		sel.Origin = "human_interactive"
	}
	if r.Submission.ReviewProof == "" {
		return sel, nil
	}
	if err = s.verifyCrewReview(r.Submission.ReviewProof, p, r, sel, now); err != nil {
		return nil, err
	}
	role, err := crewMember(ctx, tx, p, r.ProjectID, sel.Decider)
	if err != nil {
		return nil, err
	}
	if !crewDirector(role) {
		return nil, ErrForbidden
	}
	// The task lock serializes this check with insertion. Replays of the exact
	// event already returned its original receipt before reaching this point.
	var reused bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM studio.project_crew_events
 WHERE organization_id=$1 AND project_id=$2 AND task_id=$3 AND action='select'
 AND receipt#>>'{selection,conversation_id}'=$4 AND receipt#>>'{selection,reply_id}'=$5)`,
		p.OrganizationID, r.ProjectID, r.TaskID, sel.Conversation, sel.Reply).Scan(&reused)
	if err != nil {
		return nil, err
	}
	if reused {
		return nil, ErrConflict
	}
	return sel, nil
}
