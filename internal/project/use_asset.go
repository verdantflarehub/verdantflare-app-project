package project

import "context"

func (s *Service) UseAsset(ctx context.Context, p Principal, r UseAssetRequest) (Result, error) {
	if !ValidID(r.AssetID) || !ValidID(r.VersionID) || !ValidID(r.ExpectedRevisionID) || !ValidID(r.CommitID) || !validText(r.Purpose) {
		return Result{}, ErrInvalid
	}
	if e := writable(ctx, s.db, p, r.ProjectID); e != nil {
		return Result{}, e
	}
	previous, _, e := revision(ctx, s.db, p.OrganizationID, r.ProjectID, r.ExpectedRevisionID)
	if e != nil {
		return Result{}, e
	}
	if r.AssignUnscoped && !assignableAsset(previous, r) {
		return Result{}, ErrInvalid
	}
	return s.Commit(ctx, p, useAssetCommit(previous, r))
}

// Moving a legacy reference is explicit. Never replace another binding during assignment.
func assignableAsset(previous Manifest, r UseAssetRequest) bool {
	found := false
	for _, a := range previous.AssetRefs {
		if a.AssetID != r.AssetID || a.Purpose != r.Purpose {
			continue
		}
		if a.Target == r.Target {
			return false
		}
		if a.Target == "" && a.VersionID == r.VersionID {
			found = true
		}
	}
	return r.Target != "" && found
}

func useAssetCommit(previous Manifest, r UseAssetRequest) CommitRequest {
	refs := []AssetRef{}
	for _, a := range previous.AssetRefs {
		if a.AssetID == r.AssetID && a.Purpose == r.Purpose && (a.Target == r.Target || r.AssignUnscoped && a.Target == "" && a.VersionID == r.VersionID) {
			continue
		}
		refs = append(refs, a)
	}
	refs = append(refs, AssetRef{AssetID: r.AssetID, VersionID: r.VersionID, Purpose: r.Purpose, Target: r.Target})
	return CommitRequest{ProjectID: r.ProjectID, ExpectedRevisionID: r.ExpectedRevisionID, CommitID: r.CommitID, Changes: &Changes{AssetRefs: &refs}}
}
