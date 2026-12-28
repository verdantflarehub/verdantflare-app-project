package project

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"path"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/verdantflarehub/verdantflare-app-project/internal/strictjson"
)

const (
	defaultCharacterCardsLimit       = 24
	maxCharacterCardsLimit           = 50
	maxCharacterCardsCursorBytes     = 4096
	maxAppearanceContentReads        = 200
	appearanceDerivedIndexThreshold  = 1000
	appearanceCandidateWarnThreshold = 5000
)

// CursorStaleError signals that the scanned appearance prefix changed since the
// first page snapshot and the client should silently reload from page 1.
type CursorStaleError struct{}

func (e *CursorStaleError) Error() string { return ErrInvalid.Error() }
func (e *CursorStaleError) Unwrap() error { return ErrInvalid }

type CharacterCardsRequest struct {
	ProjectID string `json:"project_id"`
	CardKind  string `json:"card_kind"`
	Cursor    string `json:"cursor,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}

type CardCover struct {
	ProjectID  string `json:"project_id"`
	RevisionID string `json:"revision_id"`
	FileID     string `json:"file_id"`
}

type CardSource struct {
	ProjectID string `json:"project_id"`
	UnitKind  string `json:"unit_kind"`
	UnitKey   string `json:"unit_key"`
}

type PinnedRevision struct {
	RevisionID string `json:"revision_id"`
	Latest     bool   `json:"latest"`
}

type CharacterCard struct {
	CardKind       string          `json:"card_kind"`
	Title          string          `json:"title"`
	Cover          *CardCover      `json:"cover"`
	Badge          string          `json:"badge,omitempty"`
	Count          *int            `json:"count,omitempty"`
	RoleLabel      string          `json:"role_label,omitempty"`
	Source         CardSource      `json:"source"`
	PinnedRevision *PinnedRevision `json:"pinned_revision,omitempty"`
	Editable       bool            `json:"editable"`
	Action         string          `json:"action"`
	Access         string          `json:"access"`
	UpdatedAt      string          `json:"updated_at,omitempty"`
}

type CharacterCardsResult struct {
	Cards      []CharacterCard `json:"cards"`
	NextCursor string          `json:"next_cursor,omitempty"`
	Total      *int            `json:"total,omitempty"`
}

type albumCursor struct {
	V          int    `json:"v"`
	ProjectID  string `json:"p"`
	CardKind   string `json:"k"`
	RevisionID string `json:"r"`
	Offset     int    `json:"o"`
}

type appearanceBoundary struct {
	ProjectID  string `json:"p"`
	RevisionID string `json:"r"`
	NextUnit   int    `json:"u"`
}

type appearanceCursor struct {
	V            int                 `json:"v"`
	ProjectID    string              `json:"p"`
	CardKind     string              `json:"k"`
	SnapshotAt   string              `json:"t"`
	Scanned      int                 `json:"n"`
	Boundary     *appearanceBoundary `json:"b,omitempty"`
	PrefixDigest string              `json:"h"`
}

type appearanceCandidate struct {
	ProjectID  string
	Name       string
	Category   string
	RevisionID string
	CreatedAt  time.Time
}

func encodeCursor(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeStrictCursor(raw string, dst any) error {
	if raw == "" || len(raw) > maxCharacterCardsCursorBytes {
		return ErrInvalid
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || len(b) == 0 || len(b) > maxCharacterCardsCursorBytes {
		return ErrInvalid
	}
	if strictjson.Decode(bytes.NewReader(b), maxCharacterCardsCursorBytes, dst) != nil {
		return ErrInvalid
	}
	return nil
}

func decodeAlbumCursor(raw, projectID string) (*albumCursor, error) {
	var cur albumCursor
	if err := decodeStrictCursor(raw, &cur); err != nil {
		return nil, ErrInvalid
	}
	if cur.V != 1 || cur.ProjectID != projectID || cur.CardKind != "album" || !ValidID(cur.RevisionID) || cur.Offset < 1 {
		return nil, ErrInvalid
	}
	return &cur, nil
}

func decodeAppearanceCursor(raw, projectID string) (*appearanceCursor, time.Time, error) {
	var cur appearanceCursor
	if err := decodeStrictCursor(raw, &cur); err != nil {
		return nil, time.Time{}, ErrInvalid
	}
	if cur.V != 1 || cur.ProjectID != projectID || cur.CardKind != "appearance" || cur.Scanned < 1 || !sha256HexPattern.MatchString(cur.PrefixDigest) {
		return nil, time.Time{}, ErrInvalid
	}
	t0, err := time.Parse(time.RFC3339Nano, cur.SnapshotAt)
	if err != nil || t0.IsZero() {
		return nil, time.Time{}, ErrInvalid
	}
	if cur.Boundary != nil {
		if !ValidID(cur.Boundary.ProjectID) || !ValidID(cur.Boundary.RevisionID) || cur.Boundary.NextUnit < 1 {
			return nil, time.Time{}, ErrInvalid
		}
	}
	return &cur, t0.UTC(), nil
}

func appearancePrefixDigest(candidates []appearanceCandidate, n int) string {
	h := sha256.New()
	for i := 0; i < n; i++ {
		_, _ = h.Write([]byte(candidates[i].ProjectID))
		_, _ = h.Write([]byte{':'})
		_, _ = h.Write([]byte(candidates[i].RevisionID))
		_, _ = h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func validateAppearancePrefix(candidates []appearanceCandidate, cur *appearanceCursor) error {
	if cur == nil {
		return nil
	}
	if cur.Scanned > len(candidates) {
		return &CursorStaleError{}
	}
	if cur.Boundary != nil {
		b := candidates[cur.Scanned-1]
		if b.ProjectID != cur.Boundary.ProjectID || b.RevisionID != cur.Boundary.RevisionID {
			return &CursorStaleError{}
		}
	}
	if appearancePrefixDigest(candidates, cur.Scanned) != cur.PrefixDigest {
		return &CursorStaleError{}
	}
	return nil
}

func validCardUnitKey(key string) bool {
	return characterKeyPattern.MatchString(key)
}

func isImagePath(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
		return true
	default:
		return false
	}
}

func mapCastRoleLabel(role string) string {
	switch role {
	case "lead":
		return "主演"
	case "support":
		return "配角"
	case "cameo":
		return "客串"
	default:
		return ""
	}
}

func joinCardTitle(projectName, unitName, unitKey string) string {
	p := strings.TrimSpace(projectName)
	u := strings.TrimSpace(unitName)
	if u == "" {
		u = strings.TrimSpace(unitKey)
	}
	if p == "" {
		return u
	}
	if u == "" {
		return p
	}
	return p + " · " + u
}

func dramaCharacterCoverFileID(g contentObject, manifestFiles map[string]File) string {
	check := func(fid string) bool {
		if !ValidID(fid) {
			return false
		}
		f, ok := manifestFiles[fid]
		return ok && isImagePath(f.Path)
	}
	// A version pinned for one shot isn't the portrait of the whole cast
	// member. Only an explicit shared selection can promote it to that cover.
	selected := map[string]bool{}
	for _, raw := range listOf(g["selected_versions"]) {
		selected[str(objectOf(raw)["version_key"])] = true
	}
	fallback := ""
	for _, rawV := range listOf(g["versions"]) {
		v := objectOf(rawV)
		key := str(v["key"])
		if !selected[key] && shotLookKey.MatchString(key) {
			continue
		}
		for _, rawRef := range listOf(v["file_refs"]) {
			fid := str(objectOf(rawRef)["file_id"])
			if !check(fid) {
				continue
			}
			if selected[key] {
				return fid
			}
			if fallback == "" {
				fallback = fid
			}
			break
		}
	}
	if fallback != "" {
		return fallback
	}
	for _, rawID := range listOf(g["file_ids"]) {
		fid := str(rawID)
		if check(fid) {
			return fid
		}
	}
	for _, rawID := range listOf(g["reference_file_ids"]) {
		fid := str(rawID)
		if check(fid) {
			return fid
		}
	}
	return ""
}

func extractAlbumCards(charProjectID, pinnedRevID, updatedAt string, manifest Manifest, root contentObject, canWrite bool, offset, limit int) (CharacterCardsResult, error) {
	extensions := listOf(objectOf(root["character"])["extensions"])
	total := len(extensions)
	if offset > total {
		return CharacterCardsResult{}, ErrInvalid
	}
	manifestFiles := map[string]File{}
	for _, f := range manifest.Files {
		manifestFiles[f.ID] = f
	}
	cards := []CharacterCard{}
	nextIdx := offset
	for ; nextIdx < total && len(cards) < limit; nextIdx++ {
		ext := objectOf(extensions[nextIdx])
		extKey := str(ext["key"])
		if !validCardUnitKey(extKey) {
			log.Printf("warning: character_cards skipped invalid character extension unit_key (project_id=%s revision_id=%s len=%d)", charProjectID, pinnedRevID, len(extKey))
			continue
		}
		title := strings.TrimSpace(str(ext["title"]))
		if title == "" {
			title = extKey
		}
		resCount := len(listOf(ext["result_file_ids"]))
		var cover *CardCover
		if fid := str(ext["image_file_id"]); ValidID(fid) {
			if _, ok := manifestFiles[fid]; ok {
				cover = &CardCover{ProjectID: charProjectID, RevisionID: pinnedRevID, FileID: fid}
			}
		}
		cards = append(cards, CharacterCard{
			CardKind:  "album",
			Title:     title,
			Cover:     cover,
			Badge:     "写真集",
			Count:     &resCount,
			Source:    CardSource{ProjectID: charProjectID, UnitKind: "character_extension", UnitKey: extKey},
			Editable:  canWrite,
			Action:    "open_local",
			Access:    "ok",
			UpdatedAt: updatedAt,
		})
	}
	nextCursor := ""
	if nextIdx < total {
		nextCursor = encodeCursor(albumCursor{
			V:          1,
			ProjectID:  charProjectID,
			CardKind:   "album",
			RevisionID: pinnedRevID,
			Offset:     nextIdx,
		})
	}
	return CharacterCardsResult{Cards: cards, NextCursor: nextCursor, Total: &total}, nil
}

func extractDramaAppearanceCards(projectID, revisionID, projectName, updatedAt string, manifest Manifest, root contentObject, charProjectID, charHeadRevID string) []CharacterCard {
	drama := objectOf(root["ai_short_drama"])
	if drama == nil {
		return nil
	}
	manifestFiles := map[string]File{}
	for _, f := range manifest.Files {
		manifestFiles[f.ID] = f
	}
	for _, raw := range listOf(drama["globals"]) {
		g := objectOf(raw)
		if g["kind"] != "character" {
			continue
		}
		cs := objectOf(g["character_source"])
		if cs == nil || str(cs["project_id"]) != charProjectID {
			continue
		}
		unitKey := str(g["key"])
		if !validCardUnitKey(unitKey) {
			log.Printf("warning: character_cards skipped invalid drama global unit_key (project_id=%s revision_id=%s len=%d)", projectID, revisionID, len(unitKey))
			return nil
		}
		var cover *CardCover
		if fid := dramaCharacterCoverFileID(g, manifestFiles); fid != "" {
			cover = &CardCover{ProjectID: projectID, RevisionID: revisionID, FileID: fid}
		}
		var pinned *PinnedRevision
		if refRevID := str(cs["revision_id"]); ValidID(refRevID) {
			pinned = &PinnedRevision{RevisionID: refRevID, Latest: refRevID == charHeadRevID}
		}
		return []CharacterCard{{
			CardKind:       "appearance",
			Title:          joinCardTitle(projectName, str(g["name"]), unitKey),
			Cover:          cover,
			Badge:          "短剧",
			Source:         CardSource{ProjectID: projectID, UnitKind: "drama_character", UnitKey: unitKey},
			PinnedRevision: pinned,
			Editable:       false,
			Action:         "open_source",
			Access:         "ok",
			UpdatedAt:      updatedAt,
		}}
	}
	return nil
}

func extractVideoAppearanceCards(projectID, revisionID, projectName, updatedAt string, manifest Manifest, root contentObject, charProjectID, charHeadRevID string, charRevisions map[string]bool) []CharacterCard {
	video := objectOf(root["video"])
	if video == nil {
		return nil
	}
	manifestFiles := map[string]File{}
	for _, f := range manifest.Files {
		manifestFiles[f.ID] = f
	}
	for _, raw := range listOf(video["cast"]) {
		item := objectOf(raw)
		if str(item["project_id"]) != charProjectID {
			continue
		}
		// video.cast has no write-time source validation, so enforce read-only
		// consistency: cast[].revision_id must be an actual revision of this character.
		refRevID := str(item["revision_id"])
		if !ValidID(refRevID) || !charRevisions[refRevID] {
			continue
		}
		unitKey := str(item["key"])
		if !validCardUnitKey(unitKey) {
			log.Printf("warning: character_cards skipped invalid video cast unit_key (project_id=%s revision_id=%s len=%d)", projectID, revisionID, len(unitKey))
			continue
		}
		var cover *CardCover
		if fid := str(item["portrait_file_id"]); ValidID(fid) {
			if _, ok := manifestFiles[fid]; ok {
				cover = &CardCover{ProjectID: projectID, RevisionID: revisionID, FileID: fid}
			}
		}
		return []CharacterCard{{
			CardKind:       "appearance",
			Title:          joinCardTitle(projectName, str(item["name"]), unitKey),
			Cover:          cover,
			Badge:          "创意视频",
			RoleLabel:      mapCastRoleLabel(str(item["role"])),
			Source:         CardSource{ProjectID: projectID, UnitKind: "video_cast", UnitKey: unitKey},
			PinnedRevision: &PinnedRevision{RevisionID: refRevID, Latest: refRevID == charHeadRevID},
			Editable:       false,
			Action:         "open_source",
			Access:         "ok",
			UpdatedAt:      updatedAt,
		}}
	}
	return nil
}

func extractMusicAppearanceCards(projectID, revisionID, projectName, updatedAt string, manifest Manifest, root contentObject, charProjectID, charHeadRevID string) []CharacterCard {
	music := objectOf(root["music"])
	if music == nil {
		return nil
	}
	manifestFiles := map[string]File{}
	for _, f := range manifest.Files {
		manifestFiles[f.ID] = f
	}
	var out []CharacterCard
	for _, rawMV := range listOf(music["mvs"]) {
		mv := objectOf(rawMV)
		unitKey := str(mv["key"])
		if !validCardUnitKey(unitKey) {
			log.Printf("warning: character_cards skipped invalid music mv unit_key (project_id=%s revision_id=%s len=%d)", projectID, revisionID, len(unitKey))
			continue
		}
		var matchedMember contentObject
		var matchedSource contentObject
		for _, rawMember := range listOf(mv["cast"]) {
			member := objectOf(rawMember)
			cs := objectOf(member["character_source"])
			if cs != nil && str(cs["project_id"]) == charProjectID {
				matchedMember = member
				matchedSource = cs
				break
			}
		}
		if matchedMember == nil {
			continue
		}
		var cover *CardCover
		if fid := str(mv["image_file_id"]); ValidID(fid) {
			if _, ok := manifestFiles[fid]; ok {
				cover = &CardCover{ProjectID: projectID, RevisionID: revisionID, FileID: fid}
			}
		}
		var pinned *PinnedRevision
		if refRevID := str(matchedSource["revision_id"]); ValidID(refRevID) {
			pinned = &PinnedRevision{RevisionID: refRevID, Latest: refRevID == charHeadRevID}
		}
		out = append(out, CharacterCard{
			CardKind:       "appearance",
			Title:          joinCardTitle(projectName, str(mv["title"]), unitKey),
			Cover:          cover,
			Badge:          "MV",
			RoleLabel:      mapCastRoleLabel(str(matchedMember["role"])),
			Source:         CardSource{ProjectID: projectID, UnitKind: "music_mv", UnitKey: unitKey},
			PinnedRevision: pinned,
			Editable:       false,
			Action:         "open_source",
			Access:         "ok",
			UpdatedAt:      updatedAt,
		})
	}
	return out
}

func scanAppearancePage(
	charProjectID string,
	t0Str string,
	limit int,
	maxReads int,
	candidates []appearanceCandidate,
	cur *appearanceCursor,
	readCandidate func(appearanceCandidate) ([]CharacterCard, error),
) (CharacterCardsResult, int, error) {
	if err := validateAppearancePrefix(candidates, cur); err != nil {
		return CharacterCardsResult{}, 0, err
	}
	startIdx := 0
	startUnit := 0
	if cur != nil {
		if cur.Boundary != nil {
			startIdx = cur.Scanned - 1
			startUnit = cur.Boundary.NextUnit
		} else {
			startIdx = cur.Scanned
		}
	}
	cards := []CharacterCard{}
	contentReads := 0
	nextCursor := ""
	for idx := startIdx; idx < len(candidates); idx++ {
		if contentReads >= maxReads {
			nextCursor = encodeCursor(appearanceCursor{
				V:            1,
				ProjectID:    charProjectID,
				CardKind:     "appearance",
				SnapshotAt:   t0Str,
				Scanned:      idx,
				PrefixDigest: appearancePrefixDigest(candidates, idx),
			})
			break
		}
		cand := candidates[idx]
		contentReads++
		matched, err := readCandidate(cand)
		if err != nil {
			return CharacterCardsResult{}, contentReads, err
		}
		unitStart := 0
		if idx == startIdx {
			unitStart = startUnit
			if unitStart > len(matched) {
				return CharacterCardsResult{}, contentReads, ErrInvalid
			}
		}
		for u := unitStart; u < len(matched); u++ {
			cards = append(cards, matched[u])
			if len(cards) == limit {
				if u+1 < len(matched) {
					nextCursor = encodeCursor(appearanceCursor{
						V:          1,
						ProjectID:  charProjectID,
						CardKind:   "appearance",
						SnapshotAt: t0Str,
						Scanned:    idx + 1,
						Boundary: &appearanceBoundary{
							ProjectID:  cand.ProjectID,
							RevisionID: cand.RevisionID,
							NextUnit:   u + 1,
						},
						PrefixDigest: appearancePrefixDigest(candidates, idx+1),
					})
				} else if idx+1 < len(candidates) {
					nextCursor = encodeCursor(appearanceCursor{
						V:            1,
						ProjectID:    charProjectID,
						CardKind:     "appearance",
						SnapshotAt:   t0Str,
						Scanned:      idx + 1,
						PrefixDigest: appearancePrefixDigest(candidates, idx+1),
					})
				}
				return CharacterCardsResult{Cards: cards, NextCursor: nextCursor}, contentReads, nil
			}
		}
	}
	return CharacterCardsResult{Cards: cards, NextCursor: nextCursor}, contentReads, nil
}

func (s *Service) readProjectContentDoc(ctx context.Context, p Principal, m Manifest, revisionID string) (contentObject, bool, error) {
	for _, doc := range m.DomainDocuments {
		if doc.Type != "project-content" {
			continue
		}
		for _, f := range m.Files {
			if f.ID == doc.FileID {
				data, err := s.cachedRead(ctx, p, f.Content, Access{ProjectID: m.ProjectID, RevisionID: revisionID}, MaxManifestBytes)
				if err != nil {
					return nil, false, err
				}
				var root contentObject
				if json.Unmarshal(data, &root) != nil || root == nil {
					return nil, false, nil
				}
				return root, true, nil
			}
		}
		return nil, false, nil
	}
	return nil, false, nil
}

func (s *Service) loadCharacterRevisionSet(ctx context.Context, orgID, charProjectID string) (map[string]bool, error) {
	rows, err := s.db.Query(ctx, `SELECT revision_id::text FROM studio.project_revisions WHERE organization_id=$1 AND project_id=$2`, orgID, charProjectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	revs := map[string]bool{}
	for rows.Next() {
		var revID string
		if err := rows.Scan(&revID); err != nil {
			return nil, err
		}
		revs[revID] = true
	}
	return revs, rows.Err()
}

func (s *Service) listAppearanceCandidates(ctx context.Context, orgID, subjectID string, t0 time.Time) ([]appearanceCandidate, error) {
	rows, err := s.db.Query(ctx, `
		SELECT p.project_id::text, p.name, p.category, r.revision_id::text, r.created_at
		FROM studio.projects p
		JOIN studio.project_members m
		  ON m.organization_id = p.organization_id
		 AND m.project_id = p.project_id
		 AND m.subject_id = $2
		JOIN LATERAL (
			SELECT r.revision_id, r.created_at
			FROM studio.project_revisions r
			WHERE r.organization_id = p.organization_id
			  AND r.project_id = p.project_id
			  AND r.created_at <= $3
			ORDER BY r.created_at DESC, r.revision_id DESC
			LIMIT 1
		) r ON true
		WHERE p.organization_id = $1
		  AND NOT p.deleted
		  AND p.head_revision_id IS NOT NULL
		  AND p.category IN ('ai_short_drama', 'video', 'music')
		  AND p.created_at <= $3
		ORDER BY r.created_at DESC, p.project_id DESC`, orgID, subjectID, t0)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	candidates := []appearanceCandidate{}
	for rows.Next() {
		var c appearanceCandidate
		if err := rows.Scan(&c.ProjectID, &c.Name, &c.Category, &c.RevisionID, &c.CreatedAt); err != nil {
			return nil, err
		}
		c.CreatedAt = c.CreatedAt.UTC()
		candidates = append(candidates, c)
	}
	return candidates, rows.Err()
}

// CharacterCards serves read-only album and cross-project appearance cards for a character project.
func (s *Service) CharacterCards(ctx context.Context, p Principal, req CharacterCardsRequest) (CharacterCardsResult, error) {
	if !p.Valid() {
		return CharacterCardsResult{}, ErrForbidden
	}
	if !ValidID(req.ProjectID) {
		return CharacterCardsResult{}, ErrInvalid
	}
	if req.CardKind != "album" && req.CardKind != "appearance" {
		return CharacterCardsResult{}, ErrInvalid
	}
	limit := req.Limit
	if limit == 0 {
		limit = defaultCharacterCardsLimit
	}
	if limit < 1 || limit > maxCharacterCardsLimit {
		return CharacterCardsResult{}, ErrInvalid
	}
	var (
		albumCur      *albumCursor
		appearanceCur *appearanceCursor
		snapshotAt    time.Time
		err           error
	)
	if req.Cursor != "" {
		if req.CardKind == "album" {
			albumCur, err = decodeAlbumCursor(req.Cursor, req.ProjectID)
		} else {
			appearanceCur, snapshotAt, err = decodeAppearanceCursor(req.Cursor, req.ProjectID)
		}
		if err != nil {
			return CharacterCardsResult{}, err
		}
	}
	if s.db == nil {
		return CharacterCardsResult{}, ErrDependency
	}
	memberRole, err := role(ctx, s.db, p, req.ProjectID)
	if err != nil {
		return CharacterCardsResult{}, err
	}
	var charOrgID, category, headRevID string
	err = s.db.QueryRow(ctx, `SELECT organization_id::text, category, COALESCE(head_revision_id::text, '') FROM studio.projects WHERE organization_id=$1 AND project_id=$2 AND NOT deleted`, p.OrganizationID, req.ProjectID).Scan(&charOrgID, &category, &headRevID)
	if errors.Is(err, pgx.ErrNoRows) {
		return CharacterCardsResult{}, ErrForbidden
	}
	if err != nil {
		return CharacterCardsResult{}, err
	}
	if category != "character" {
		return CharacterCardsResult{}, ErrInvalid
	}

	if req.CardKind == "album" {
		return s.characterAlbumCards(ctx, p, charOrgID, req.ProjectID, headRevID, memberRole, albumCur, limit)
	}
	return s.characterAppearanceCards(ctx, p, charOrgID, req.ProjectID, headRevID, appearanceCur, snapshotAt, limit)
}

func (s *Service) characterAlbumCards(ctx context.Context, p Principal, charOrgID, charProjectID, headRevID, memberRole string, cur *albumCursor, limit int) (CharacterCardsResult, error) {
	pinnedRevID := headRevID
	offset := 0
	if cur != nil {
		pinnedRevID = cur.RevisionID
		offset = cur.Offset
	}
	if pinnedRevID == "" {
		zero := 0
		return CharacterCardsResult{Cards: []CharacterCard{}, Total: &zero}, nil
	}
	manifest, _, err := revision(ctx, s.db, charOrgID, charProjectID, pinnedRevID)
	if errors.Is(err, ErrNotFound) {
		return CharacterCardsResult{}, ErrInvalid
	}
	if err != nil {
		return CharacterCardsResult{}, err
	}
	var revCreated time.Time
	if err := s.db.QueryRow(ctx, `SELECT created_at FROM studio.project_revisions WHERE organization_id=$1 AND project_id=$2 AND revision_id=$3`, charOrgID, charProjectID, pinnedRevID).Scan(&revCreated); err != nil {
		return CharacterCardsResult{}, err
	}
	root, _, err := s.readProjectContentDoc(ctx, p, manifest, pinnedRevID)
	if err != nil {
		return CharacterCardsResult{}, err
	}
	canWrite := memberRole == "owner" || memberRole == "editor"
	return extractAlbumCards(charProjectID, pinnedRevID, revCreated.UTC().Format(time.RFC3339), manifest, root, canWrite, offset, limit)
}

func (s *Service) loadManifestBatch(ctx context.Context, orgID string, cands []appearanceCandidate) (map[string]Manifest, error) {
	if len(cands) == 0 {
		return nil, nil
	}
	revIDs := make([]string, len(cands))
	expectedProj := make(map[string]string, len(cands))
	for i, c := range cands {
		revIDs[i] = c.RevisionID
		expectedProj[c.RevisionID] = c.ProjectID
	}
	rows, err := s.db.Query(ctx, `SELECT project_id::text, revision_id::text, manifest_json FROM studio.project_revisions WHERE organization_id=$1 AND revision_id = ANY($2::uuid[])`, orgID, revIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]Manifest, len(cands))
	for rows.Next() {
		var projID, revID string
		var raw []byte
		if err := rows.Scan(&projID, &revID, &raw); err != nil {
			return nil, err
		}
		if expectedProj[revID] != projID {
			continue
		}
		var m Manifest
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		out[revID] = m
	}
	return out, rows.Err()
}

func (s *Service) characterAppearanceCards(ctx context.Context, p Principal, charOrgID, charProjectID, headRevID string, cur *appearanceCursor, snapshotAt time.Time, limit int) (CharacterCardsResult, error) {
	if cur == nil {
		if err := s.db.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&snapshotAt); err != nil {
			return CharacterCardsResult{}, err
		}
		snapshotAt = snapshotAt.UTC()
	}
	t0Str := snapshotAt.UTC().Format(time.RFC3339Nano)
	candidates, err := s.listAppearanceCandidates(ctx, charOrgID, p.SubjectID, snapshotAt)
	if err != nil {
		return CharacterCardsResult{}, err
	}
	if len(candidates) > appearanceCandidateWarnThreshold {
		log.Printf("warning: character_cards appearance candidate count %d exceeds %d (organization_id=%s project_id=%s)", len(candidates), appearanceCandidateWarnThreshold, charOrgID, charProjectID)
	} else if len(candidates) > appearanceDerivedIndexThreshold {
		log.Printf("info: character_cards appearance candidate count %d exceeds derived-index threshold %d (organization_id=%s project_id=%s)", len(candidates), appearanceDerivedIndexThreshold, charOrgID, charProjectID)
	}

	// Pre-index candidates by revision_id so we can batch-fetch manifest_json in small
	// windows without prefetching content bytes beyond the scan budget.
	candIndex := make(map[string]int, len(candidates))
	for i, c := range candidates {
		candIndex[c.RevisionID] = i
	}
	manifests := map[string]Manifest{}
	readsSoFar := 0

	var charRevisions map[string]bool
	res, _, err := scanAppearancePage(charProjectID, t0Str, limit, maxAppearanceContentReads, candidates, cur, func(cand appearanceCandidate) ([]CharacterCard, error) {
		manifest, ok := manifests[cand.RevisionID]
		if !ok {
			idx := candIndex[cand.RevisionID]
			remainingBudget := maxAppearanceContentReads - readsSoFar
			chunk := limit
			if chunk > remainingBudget {
				chunk = remainingBudget
			}
			if chunk < 1 {
				chunk = 1
			}
			end := idx + chunk
			if end > len(candidates) {
				end = len(candidates)
			}
			batch, err := s.loadManifestBatch(ctx, charOrgID, candidates[idx:end])
			if err != nil {
				return nil, err
			}
			for k, v := range batch {
				manifests[k] = v
			}
			manifest, ok = manifests[cand.RevisionID]
			if !ok {
				return nil, nil
			}
		}
		readsSoFar++
		root, docOK, err := s.readProjectContentDoc(ctx, p, manifest, cand.RevisionID)
		if errors.Is(err, ErrForbidden) || errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		if err != nil || !docOK {
			return nil, err
		}
		projectName := strings.TrimSpace(manifest.Name)
		if projectName == "" {
			projectName = cand.Name
		}
		updatedAt := cand.CreatedAt.UTC().Format(time.RFC3339)
		switch cand.Category {
		case "ai_short_drama":
			return extractDramaAppearanceCards(cand.ProjectID, cand.RevisionID, projectName, updatedAt, manifest, root, charProjectID, headRevID), nil
		case "video":
			if charRevisions == nil {
				charRevisions, err = s.loadCharacterRevisionSet(ctx, charOrgID, charProjectID)
				if err != nil {
					return nil, err
				}
			}
			return extractVideoAppearanceCards(cand.ProjectID, cand.RevisionID, projectName, updatedAt, manifest, root, charProjectID, headRevID, charRevisions), nil
		case "music":
			return extractMusicAppearanceCards(cand.ProjectID, cand.RevisionID, projectName, updatedAt, manifest, root, charProjectID, headRevID), nil
		default:
			return nil, nil
		}
	})
	if err != nil {
		return CharacterCardsResult{}, err
	}
	return res, nil
}
