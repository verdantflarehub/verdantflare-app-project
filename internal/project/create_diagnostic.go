package project

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
)

// Private to the request. Never attach the reason to a public error, in
// particular when distinguishing a missing group from a membership denial.
type createDiagnostic struct {
	reason  string
	groupID string
}

func diagnosticRef(id string) string {
	if id == "" {
		return "absent"
	}
	if !ValidID(id) {
		return "invalid"
	}
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:8])
}

func (d *createDiagnostic) invalidArguments(data []byte) {
	d.reason = "invalid_arguments"
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil {
		return
	}
	if raw, ok := fields["group_id"]; ok {
		if json.Unmarshal(raw, &d.groupID) != nil || !ValidID(d.groupID) {
			d.reason = "invalid_group_id"
		}
	} else if fields["group"] != nil || fields["groupId"] != nil {
		d.reason = "wrong_group_field"
	}
}

func (d createDiagnostic) log(ctx context.Context, p Principal, status int) {
	slog.WarnContext(ctx, "project.create.failed", "request_id", p.RequestID,
		"status", status, "reason", d.reason, "workspace_ref", diagnosticRef(p.OrganizationID),
		"subject_ref", diagnosticRef(p.SubjectID), "group_ref", diagnosticRef(d.groupID))
}
