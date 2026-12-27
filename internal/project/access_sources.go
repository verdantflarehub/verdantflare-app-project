package project

import (
	"context"
	"errors"
	"sort"

	"github.com/jackc/pgx/v5"
)

// A direct invitation is independent of a group membership. Only list other
// people's invitations on projects the caller actually owns and can manage.
type invitation struct {
	ProjectID string `json:"project_id"`
	Member    string `json:"member_id"`
	Role      string `json:"role"`
	ChangeID  string `json:"change_id,omitempty"`
	Pending   string `json:"pending,omitempty"`
}

func invitations(ctx context.Context, tx pgx.Tx, p Principal, admin bool) ([]invitation, error) {
	rows, err := tx.Query(ctx, `WITH allowed AS (
   SELECT project_id, owner_id FROM studio.projects
   WHERE organization_id=$1 AND NOT deleted AND head_revision_id IS NOT NULL
 ), subjects AS (
   SELECT project_id,subject_id FROM studio.project_direct_roles WHERE organization_id=$1
   UNION SELECT project_id,subject_id FROM studio.project_member_changes
   WHERE organization_id=$1 AND state='pending' AND requested_by=$2 AND $3
 )
 SELECT a.project_id::text,s.subject_id::text,COALESCE(d.role,'none'),
   COALESCE(c.change_id::text,''),COALESCE(c.desired_role,'')
 FROM allowed a JOIN subjects s USING(project_id)
 LEFT JOIN studio.project_direct_roles d ON d.organization_id=$1 AND d.project_id=a.project_id AND d.subject_id=s.subject_id
 LEFT JOIN studio.project_member_changes c ON c.organization_id=$1 AND c.project_id=a.project_id AND c.subject_id=s.subject_id
   AND c.state='pending' AND c.requested_by=$2 AND a.owner_id=$2 AND $3
 WHERE s.subject_id=$2 OR ($3 AND a.owner_id=$2)
 ORDER BY a.project_id,s.subject_id`, p.OrganizationID, p.SubjectID, admin)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []invitation{}
	for rows.Next() {
		var entry invitation
		if err = rows.Scan(&entry.ProjectID, &entry.Member, &entry.Role, &entry.ChangeID, &entry.Pending); err != nil {
			return nil, err
		}
		result = append(result, entry)
	}
	return result, rows.Err()
}

func (r GroupRequest) validate() error {
	member := ValidID(r.Member)
	share := ValidID(r.ProjectID)
	group := ValidID(r.GroupID)
	basic := r.Role == "reader" || r.Role == "editor" || r.Role == "none"
	if len(r.Revoke) > 0 {
		if r.Action != "member" || r.Role != "none" {
			return ErrInvalid
		}
		for project, previous := range r.Revoke {
			if !ValidID(project) || (previous != "reader" && previous != "editor") {
				return ErrInvalid
			}
		}
	}
	switch r.Action {
	case "direct":
		if member && share && basic && ValidID(r.ChangeID) && r.GroupID == "" && r.Revision == 0 && r.Name == "" {
			return nil
		}
	case "list":
		if r.GroupID == "" && r.ProjectID == "" && r.Member == "" && r.ChangeID == "" && r.Name == "" && r.Role == "" && r.Revision == 0 {
			return nil
		}
	case "create":
		if group && r.ProjectID == "" && r.Member == "" && r.ChangeID == "" && r.Role == "" && r.Revision == 0 {
			return nil
		}
	case "share", "member":
		if !group || r.Revision < 1 || r.ChangeID != "" || r.Name != "" {
			return ErrInvalid
		}
		if r.Action == "share" && share && r.Member == "" && basic || r.Action == "member" && member && r.ProjectID == "" && (basic || r.Role == "creator") {
			return nil
		}
	}
	return ErrInvalid
}

// Complete the selected revocations and the group departure in one transaction.
// Do not touch ownership, invitations of another member or pending operations.
func revokeForDeparture(ctx context.Context, tx pgx.Tx, p Principal, r GroupRequest, group *Group) error {
	if _, exists := group.Members[r.Member]; !exists {
		return ErrConflict
	}
	for id, prior := range r.Revoke {
		current, err := role(ctx, tx, p, id)
		if err != nil || current != "owner" || r.Member == p.SubjectID {
			return ErrForbidden
		}
		deleted, err := tx.Exec(ctx, `DELETE FROM studio.project_direct_roles d
   WHERE organization_id=$1 AND project_id=$2 AND subject_id=$3 AND role=$4
   AND NOT EXISTS(SELECT 1 FROM studio.project_member_changes c WHERE c.organization_id=d.organization_id
    AND c.project_id=d.project_id AND c.subject_id=d.subject_id AND c.state='pending')`, p.OrganizationID, id, r.Member, prior)
		if err != nil {
			return err
		}
		if deleted.RowsAffected() != 1 {
			return ErrConflict
		}
		if err = audit(ctx, tx, p, "project.member.none", id); err != nil {
			return err
		}
	}
	return nil
}
func affectedProjects(group Group, revoke map[string]string) []string {
	ids := make([]string, 0, len(group.Grants)+len(revoke))
	for id := range group.Grants {
		ids = append(ids, id)
	}
	for id := range revoke {
		if _, ok := group.Grants[id]; !ok {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

// AccessSource describes the caller only. It is never accepted as authority
// and does not expose other members, group identifiers or other projects.
type AccessSource struct {
	Kind string `json:"kind"`
	Role string `json:"role"`
	Name string `json:"name,omitempty"`
}
type groupAccess struct {
	Name    string `json:"name"`
	Member  string `json:"member"`
	Ceiling string `json:"ceiling"`
}

func callerSources(role, direct string, groups []groupAccess) []AccessSource {
	sources := []AccessSource{}
	if role == "owner" {
		sources = append(sources, AccessSource{Kind: "ownership", Role: "owner"})
	}
	if direct == "editor" || direct == "reader" {
		sources = append(sources, AccessSource{Kind: "direct", Role: direct})
	}
	for _, g := range groups {
		allowed := groupPermission(g.Member, g.Ceiling)
		if allowed != "none" && g.Name != "" {
			sources = append(sources, AccessSource{Kind: "group", Role: allowed, Name: g.Name})
		}
	}
	return sources
}

// Recheck access after the artifact read. One statement takes a consistent
// snapshot of the active project, current role and this caller's sources.
func (s *Service) currentOpenAccess(ctx context.Context, p Principal, project string, result *OpenResult) error {
	var member, direct, category string
	var owner, space bool
	var groups []groupAccess
	err := s.db.QueryRow(ctx, `
 SELECT p.creation_space,p.category,p.owner_id=$3::uuid,COALESCE(m.role,'reader'),p.head_revision_id::text,p.lifecycle_version,COALESCE(d.role,''),
 COALESCE((SELECT jsonb_agg(jsonb_build_object('name',g.name,'member',g.members->>m.subject_id::text,'ceiling',g.grants->>p.project_id::text) ORDER BY g.name,g.group_id)
 FROM studio.project_groups g WHERE g.organization_id=p.organization_id
 AND g.members ? m.subject_id::text AND g.grants ? p.project_id::text),'[]'::jsonb)
 FROM studio.projects p LEFT JOIN studio.project_members m
 ON m.organization_id=p.organization_id AND m.project_id=p.project_id AND m.subject_id=$3
 LEFT JOIN studio.project_direct_roles d ON d.organization_id=m.organization_id AND d.project_id=m.project_id AND d.subject_id=m.subject_id
 WHERE p.organization_id=$1 AND p.project_id=$2 AND (p.creation_space OR m.subject_id IS NOT NULL)
 AND NOT p.deleted AND p.head_revision_id IS NOT NULL`,
		p.OrganizationID, project, p.SubjectID).Scan(&space, &category, &owner, &member, &result.HeadRevisionID, &result.LifecycleVersion, &direct, &groups)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	if member != "reader" && member != "owner" && member != "editor" {
		return ErrForbidden
	}
	result.CanDelete = !space && canChangeLifecycle(category, member, owner, lifecycleAdmin(ctx, p))
	result.CanWrite = member == "owner" || member == "editor"
	result.AccessSources = callerSources(member, direct, groups)
	return nil
}
