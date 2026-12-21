package project

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"strings"
)

type Group struct {
	ID       string            `json:"group_id"`
	Name     string            `json:"name"`
	Revision int64             `json:"revision"`
	Members  map[string]string `json:"members"`
	Grants   map[string]string `json:"grants"`
}
type GroupRequest struct {
	ChangeID  string            `json:"change_id,omitempty"`
	Revoke    map[string]string `json:"revoke,omitempty"`
	Action    string            `json:"action"`
	GroupID   string            `json:"group_id,omitempty"`
	Revision  int64             `json:"revision,omitempty"`
	Name      string            `json:"name,omitempty"`
	ProjectID string            `json:"project_id,omitempty"`
	Member    string            `json:"member_id,omitempty"`
	Role      string            `json:"role,omitempty"`
}

func groupPermission(member, ceiling string) string {
	if member != "reader" && member != "editor" && member != "creator" || ceiling != "reader" && ceiling != "editor" {
		return "none"
	}
	if member != "reader" && ceiling == "editor" {
		return "editor"
	}
	return "reader"
}
func effectiveRole(direct string, groups []Group, project, subject string) string {
	if direct == "owner" || direct == "editor" {
		return direct
	}
	result := "none"
	if direct == "reader" {
		result = "reader"
	}
	for _, g := range groups {
		switch groupPermission(g.Members[subject], g.Grants[project]) {
		case "editor":
			return "editor"
		case "reader":
			result = "reader"
		}
	}
	return result
}
func groupsFor(ctx context.Context, tx pgx.Tx, org string) ([]Group, error) {
	rows, err := tx.Query(ctx, "SELECT group_id::text,name,revision,members,grants FROM studio.project_groups WHERE organization_id=$1 ORDER BY name", org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	groups := []Group{}
	for rows.Next() {
		var g Group
		if err = rows.Scan(&g.ID, &g.Name, &g.Revision, &g.Members, &g.Grants); err != nil {
			return nil, err
		}
		groups = append(groups, g)
	}
	return groups, rows.Err()
}
func directRole(ctx context.Context, tx pgx.Tx, org, project, subject string) (string, error) {
	var role string
	err := tx.QueryRow(ctx, "SELECT role FROM studio.project_direct_roles WHERE organization_id=$1 AND project_id=$2 AND subject_id=$3", org, project, subject).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "none", nil
	}
	return role, err
}
func setEffectiveRole(ctx context.Context, tx pgx.Tx, org, project, subject, role string) error {
	var err error
	if role == "none" {
		_, err = tx.Exec(ctx, "DELETE FROM studio.project_members WHERE organization_id=$1 AND project_id=$2 AND subject_id=$3 AND role<>'owner'", org, project, subject)
	} else {
		_, err = tx.Exec(ctx, "INSERT INTO studio.project_members(organization_id,project_id,subject_id,role) VALUES($1,$2,$3,$4) ON CONFLICT(organization_id,project_id,subject_id) DO UPDATE SET role=EXCLUDED.role WHERE project_members.role<>'owner'", org, project, subject, role)
	}
	return err
}
func (s *Service) syncGroup(ctx context.Context, tx pgx.Tx, p Principal, groups []Group, project, subject string) error {
	org := p.OrganizationID
	if err := advisory(ctx, tx, "member:"+org+":"+project+":"+subject); err != nil {
		return err
	}
	old, err := crewMember(ctx, tx, p, project, subject)
	if errors.Is(err, ErrForbidden) {
		old = "none"
	} else if err != nil {
		return err
	}
	if old == "owner" {
		return nil
	}
	direct, err := directRole(ctx, tx, org, project, subject)
	if err != nil {
		return err
	}
	next := effectiveRole(direct, groups, project, subject)
	if old == next {
		return nil
	}
	var pending bool
	if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM studio.project_member_changes WHERE organization_id=$1 AND project_id=$2 AND subject_id=$3 AND state='pending')", org, project, subject).Scan(&pending); err != nil {
		return err
	}
	if pending {
		return ErrConflict
	}
	if pending, err = s.coord.Store.BlockTx(ctx, tx, org, project, subject); err != nil {
		return err
	}
	if pending {
		return ErrConflict
	}
	if err = setEffectiveRole(ctx, tx, org, project, subject, next); err != nil {
		return err
	}
	return s.coord.Store.ChangedTx(ctx, tx, org, project, subject)
}

func (s *Service) Collaboration(ctx context.Context, p Principal, admin bool, r GroupRequest) (any, error) {
	if !p.Valid() || !admin && r.Action != "list" {
		return nil, ErrForbidden
	}
	if err := r.validate(); err != nil {
		return nil, err
	}
	if r.Action == "direct" {
		return s.ChangeMember(ctx, p, MemberChangeRequest{ProjectID: r.ProjectID, SubjectID: r.Member, Role: r.Role, ChangeID: r.ChangeID})
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(context.Background())
	org := p.OrganizationID
	if err = advisory(ctx, tx, "groups:"+org); err != nil {
		return nil, err
	}
	groups, err := groupsFor(ctx, tx, org)
	if err != nil {
		return nil, err
	}
	switch r.Action {
	case "list":
		visible := []Group{}
		for _, g := range groups {
			if !admin {
				v, ok := g.Members[p.SubjectID]
				if !ok {
					continue
				}
				g.Members = map[string]string{p.SubjectID: v}
				for id := range g.Grants {
					g.Grants[id] = effectiveRole("none", []Group{g}, id, p.SubjectID)
				}
			}
			visible = append(visible, g)
		}
		entries, err := invitations(ctx, tx, p, admin)
		if err != nil {
			return nil, err
		}
		return map[string]any{"groups": visible, "can_manage": admin, "direct": entries}, nil
	case "create":
		r.Name = strings.TrimSpace(r.Name)
		if r.Name == "" || len([]rune(r.Name)) > 80 || !ValidID(r.GroupID) {
			return nil, ErrInvalid
		}
		changed, e := tx.Exec(ctx, "INSERT INTO studio.project_groups(organization_id,group_id,name,members) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING", org, r.GroupID, r.Name, map[string]string{p.SubjectID: "creator"})
		if e != nil {
			return nil, e
		}
		if changed.RowsAffected() != 1 {
			return nil, ErrConflict
		}
	case "member", "share":
		var g *Group
		for i := range groups {
			if groups[i].ID == r.GroupID {
				g = &groups[i]
				break
			}
		}
		if g == nil || g.Revision != r.Revision {
			return nil, ErrConflict
		}
		if r.Role != "none" && r.Role != "reader" && r.Role != "editor" && !(r.Action == "member" && r.Role == "creator") {
			return nil, ErrInvalid
		}
		target, source := r.Member, g.Members
		if r.Action == "share" {
			target, source = r.ProjectID, g.Grants
			if !ValidID(target) {
				return nil, ErrInvalid
			}
			if current, e := role(ctx, tx, p, target); e != nil || current != "owner" {
				return nil, ErrForbidden
			}
			if err = requireOrdinaryProject(ctx, tx, p, target); err != nil {
				return nil, err
			}
		}
		if !ValidID(target) {
			return nil, ErrInvalid
		}
		if len(r.Revoke) > 0 {
			if err = revokeForDeparture(ctx, tx, p, r, g); err != nil {
				return nil, err
			}
		}
		if r.Role == "none" {
			delete(source, target)
		} else {
			source[target] = r.Role
		}
		if _, err = tx.Exec(ctx, "UPDATE studio.project_groups SET revision=revision+1,members=$3,grants=$4 WHERE organization_id=$1 AND group_id=$2", org, g.ID, g.Members, g.Grants); err != nil {
			return nil, err
		}
		if r.Action == "member" {
			for _, project := range affectedProjects(*g, r.Revoke) {
				if err = s.syncGroup(ctx, tx, p, groups, project, r.Member); err != nil {
					return nil, err
				}
			}
		} else {
			for subject := range g.Members {
				if err = s.syncGroup(ctx, tx, p, groups, r.ProjectID, subject); err != nil {
					return nil, err
				}
			}
		}
	default:
		return nil, ErrInvalid
	}
	if err = audit(ctx, tx, p, "project.group."+r.Action, r.GroupID); err != nil {
		return nil, err
	}
	return map[string]any{"group_id": r.GroupID}, tx.Commit(ctx)
}
