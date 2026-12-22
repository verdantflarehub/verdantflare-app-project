package project

import (
	"context"
	"crypto/hmac"
	"strings"
)

// Rehearsal and draft share the authored shot and resolved decisions.
// Asset binding and the start check are validated separately at draft time.
// The effective duration (including old six-second inputs) determines timing.
func filmBaseline(p Principal, project, revision, version string, shot filmShot, used []filmUsage) (string, error) {
	shot.Frame = filmFrame{}
	shot.Check = nil
	shot.Decisions = nil
	shot.Duration = shot.seconds()
	return digest(struct {
		Organization, Actor, Project, Revision, Version string
		Shot                                            filmShot
		Used                                            []filmUsage
	}{p.OrganizationID, p.SubjectID, project, revision, version, shot, used})
}

func filmReceipt(key string, p Principal, op filmApply, hash string) string {
	return "v1." + hash + "." + filmMAC(key, p, op.Project, op.Expected, "vf.rehearsal/1", hash)
}

// Extract the prior commitment, never create one from the pending draft.
// An incomplete or changed value is not a legacy draft.
func receiptHash(receipt string) string {
	rest, ok := strings.CutPrefix(receipt, "v1.")
	h, _, found := strings.Cut(rest, ".")
	if !ok || !found || !filmSHA.MatchString(h) {
		return ""
	}
	return h
}

func matchRehearsal(key string, p Principal, op filmApply, used []filmUsage) (string, error) {
	expected := receiptHash(op.Receipt)
	if expected == "" {
		return "", ErrNotReady
	}
	if !hmac.Equal([]byte(op.Receipt), []byte(filmReceipt(key, p, op, expected))) {
		return "", ErrConflict
	}
	actual, err := filmBaseline(p, op.Project, op.Expected, filmIndex.Version, *op.Shot, used)
	if err != nil || actual != expected {
		return "", ErrConflict
	}
	return expected, nil
}

// Preserve the old digest only for checking an already approved pre-receipt
// record. Dropping a new commitment cannot turn its digest into a legacy one.
func previewDigest(preview filmState, baseline string) (string, error) {
	if baseline == "" {
		return digest(preview)
	}
	return digest(struct {
		Rehearsal string
		Preview   filmState
	}{baseline, preview})
}

// Check the stored preview and the actual shot/request selected for approval
// or execution, against the original draft commit. The approver can be a
// different authorized member. The rehearsal belongs to the drafting actor.
func checkFilmDraft(record commitRecord, st filmState, org, revision string) error {
	original := record.Plan.Film
	if record.State != "committed" || record.Revision != revision || record.CommitID != st.Draft || original == nil || original.Phase != "preview" || original.Draft != st.Draft || original.Digest != st.Digest {
		return ErrConflict
	}
	expected := record.Plan.FilmRehearsal
	switch st.Phase {
	case "preview":
		if expected == "" {
			return ErrNotReady
		}
	case "approved":
		if !ValidID(st.Attempt) || !validText(st.Approval) {
			return ErrConflict
		}
		st.Phase, st.Approval, st.Attempt = "preview", "", ""
	default:
		return ErrConflict
	}
	if expected != "" {
		actor := Principal{OrganizationID: org, SubjectID: record.Actor}
		actual, err := filmBaseline(actor, record.ProjectID, record.Expected, st.Version, st.Shot, st.Used)
		if err != nil || actual != expected {
			return ErrConflict
		}
	}
	for _, snapshot := range []filmState{*original, st} {
		snapshot.Digest = ""
		got, err := previewDigest(snapshot, expected)
		if err != nil || got != original.Digest {
			return ErrConflict
		}
	}
	return nil
}

func (s *Service) verifyFilmDraft(ctx context.Context, p Principal, project, revision string, st filmState) error {
	if !ValidID(st.Draft) {
		return ErrConflict
	}
	record, err := loadCommit(ctx, s.db, p.OrganizationID, project, st.Draft)
	if err != nil {
		return err
	}
	return checkFilmDraft(record, st, p.OrganizationID, revision)
}
