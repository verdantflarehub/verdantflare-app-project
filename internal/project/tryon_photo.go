package project

import "context"

const tryonPhotoPath = "/internal/v1/project/authorize_tryon_photo"

// An owner may still have shared the project. Check active ownership,
// effective membership and outstanding group grants in a single snapshot.
func (s *Service) authorizeTryOnPhoto(ctx context.Context, p Principal, id string) error {
	if !p.Valid() || !ValidID(id) {
		return ErrForbidden
	}
	var allowed bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS(
 SELECT 1 FROM studio.projects p JOIN studio.project_members m USING(organization_id,project_id)
 WHERE p.organization_id=$1 AND p.project_id=$2 AND p.owner_id=$3
 AND m.subject_id=$3 AND m.role='owner' AND NOT p.deleted AND NOT p.creation_space
 AND p.head_revision_id IS NOT NULL
 AND NOT EXISTS (SELECT 1 FROM studio.project_members x
 WHERE x.organization_id=p.organization_id AND x.project_id=p.project_id AND x.subject_id<>p.owner_id)
 AND NOT EXISTS (SELECT 1 FROM studio.project_groups g
 WHERE g.organization_id=p.organization_id AND g.grants ? p.project_id::text))`,
		p.OrganizationID, id, p.SubjectID).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrForbidden
	}
	return nil
}
