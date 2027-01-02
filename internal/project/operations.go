package project

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/verdantflarehub/verdantflare-app-project/internal/coordination"
)

var (
	ErrInvalid     = errors.New("INVALID_ARGUMENT")
	ErrForbidden   = errors.New("PERMISSION_DENIED")
	ErrNotFound    = errors.New("NOT_FOUND")
	ErrConflict    = errors.New("REVISION_CONFLICT")
	ErrIdempotency = errors.New("IDEMPOTENCY_CONFLICT")
	ErrNotReady    = errors.New("CONTENT_NOT_READY")
	ErrDependency  = errors.New("DEPENDENCY_UNAVAILABLE")
	ErrUnsupported = errors.New("UNSUPPORTED_MEDIA")
	ErrTooLarge    = errors.New("PAYLOAD_TOO_LARGE")
	ErrRateLimited = errors.New("RATE_LIMITED")
)

type ConflictError struct{ CurrentRevisionID string }

func (e *ConflictError) Error() string { return ErrConflict.Error() }
func (e *ConflictError) Unwrap() error { return ErrConflict }

func newID() string { return uuid.Must(uuid.NewV7()).String() }
func digest(v any) (string, error) {
	b, e := json.Marshal(v)
	if e != nil {
		return "", e
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}

type Principal struct {
	OrganizationID string `json:"organization_id"`
	SubjectID      string `json:"subject_id"`
	RequestID      string `json:"request_id"`
	ReviewOrigin   string `json:"-"`
}

func (p Principal) Valid() bool {
	return ValidID(p.OrganizationID) && ValidID(p.SubjectID) && ValidID(p.RequestID)
}

type SourceWork struct {
	ProjectID  string `json:"project_id"`
	RevisionID string `json:"revision_id"`
	Object     string `json:"object"`
}
type CreateRequest struct {
	CommitID         string      `json:"commit_id"`
	Name             string      `json:"name"`
	Category         string      `json:"category"`
	EntryPath        string      `json:"entry_path"`
	EntryText        string      `json:"entry_text"`
	GroupID          string      `json:"group_id,omitempty"`
	ProductionFormat string      `json:"production_format,omitempty"`
	SourceWork       *SourceWork `json:"source_work,omitempty"`
}
type MetadataChange struct {
	Name            *string `json:"name,omitempty"`
	Category        *string `json:"category,omitempty"`
	Status          *string `json:"status,omitempty"`
	EntryDocumentID *string `json:"entry_document_id,omitempty"`
}
type FileUpdate struct {
	MediaID string      `json:"artifact_id,omitempty"`
	SHA256  string      `json:"sha256,omitempty"`
	ID      string      `json:"file_id,omitempty"`
	Path    string      `json:"path"`
	Role    string      `json:"role"`
	Content *ContentRef `json:"content_ref,omitempty"`
	Text    *string     `json:"text,omitempty"`
	MIME    string      `json:"mime,omitempty"`
}
type Changes struct {
	CreativeExport  *CreativeExport    `json:"creative_export,omitempty"`
	Workbench       *[]WorkbenchChange `json:"workbench,omitempty"`
	Metadata        *MetadataChange    `json:"set_metadata,omitempty"`
	UpsertFiles     *[]FileUpdate      `json:"upsert_files,omitempty"`
	RemoveFileIDs   *[]string          `json:"remove_file_ids,omitempty"`
	Selections      *[]Selection       `json:"set_selections,omitempty"`
	AssetRefs       *[]AssetRef        `json:"set_asset_refs,omitempty"`
	RunRefs         *[]RunRef          `json:"set_run_refs,omitempty"`
	DomainDocuments *[]DomainDocument  `json:"set_domain_documents,omitempty"`
}
type CommitRequest struct {
	ProjectID          string    `json:"project_id"`
	ExpectedRevisionID string    `json:"expected_revision_id"`
	CommitID           string    `json:"commit_id"`
	Changes            *Changes  `json:"changes,omitempty"`
	Manifest           *Manifest `json:"manifest,omitempty"`
	Reselected         []string  `json:"reselected_purposes,omitempty"`
}
type Result struct {
	ProjectID   string     `json:"project_id"`
	RevisionID  string     `json:"revision_id"`
	ManifestRef ContentRef `json:"manifest_ref"`
	Manifest    Manifest   `json:"manifest"`
	Invalidated []string   `json:"invalidated_selections"`
}
type OpenResult struct {
	IndependentRange *IndependentRange `json:"independent_range,omitempty"`
	IndependentShots map[string]string `json:"independent_shots,omitempty"`
	ProductionPhase  string            `json:"production_phase,omitempty"`
	AccessSources    []AccessSource    `json:"access_sources,omitempty"`
	Result
	HeadRevisionID   string    `json:"head_revision_id"`
	ParentRevisionID string    `json:"parent_revision_id"`
	CreatedAt        time.Time `json:"created_at"`
	CanWrite         bool      `json:"can_write"`
	CanDelete        bool      `json:"can_delete"`
	LifecycleVersion int64     `json:"lifecycle_version"`
}
type CommitStatus struct {
	State             string  `json:"state"`
	RequestHash       string  `json:"request_sha256"`
	Result            *Result `json:"result,omitempty"`
	ErrorCode         string  `json:"error_code,omitempty"`
	CurrentRevisionID string  `json:"current_revision_id,omitempty"`
}
type ListRequest struct {
	IncludeMusicUsesOf    string `json:"include_music_uses_of,omitempty"`
	IncludeCreationGroups *bool  `json:"include_creation_groups,omitempty"`
	Deleted               *bool  `json:"deleted,omitempty"`
	RequireWrite          bool   `json:"require_write,omitempty"`
	Category              string `json:"category,omitempty"`
	Cursor                string `json:"cursor,omitempty"`
	Limit                 int    `json:"limit,omitempty"`
}
type ListItem struct {
	MusicUses        *[]MusicUse `json:"music_uses,omitempty"`
	SourceWork       *SourceWork `json:"source_work,omitempty"`
	ProductionFormat string      `json:"production_format,omitempty"`
	IsOwner          bool        `json:"is_owner"`
	ProjectID        string      `json:"project_id"`
	HeadRevisionID   string      `json:"head_revision_id"`
	Name             string      `json:"name"`
	Category         string      `json:"category"`
	Status           string      `json:"status"`
	CreatedAt        time.Time   `json:"created_at"`
	UpdatedAt        time.Time   `json:"updated_at"`
	CanWrite         bool        `json:"can_write"`
	CanDelete        bool        `json:"can_delete"`
	LifecycleVersion int64       `json:"lifecycle_version"`
}
type CreationGroup struct {
	ID   string `json:"group_id"`
	Name string `json:"name"`
}
type ListResult struct {
	CanCreatePersonal *bool            `json:"can_create_personal,omitempty"`
	CreationGroups    *[]CreationGroup `json:"creation_groups,omitempty"`
	Items             []ListItem       `json:"items"`
	NextCursor        string           `json:"next_cursor"`
}

type Source struct {
	WorldDraftID         string       `json:"world_draft_id,omitempty"`
	WorldDraftRevisionID string       `json:"world_draft_revision_id,omitempty"`
	Kind                 string       `json:"kind"`
	ProjectID            string       `json:"project_id,omitempty"`
	ServiceID            string       `json:"service_id,omitempty"`
	RunID                string       `json:"run_id,omitempty"`
	TaskID               string       `json:"task_id,omitempty"`
	Original             *OriginalRef `json:"original_ref,omitempty"`
	AssetID              string       `json:"asset_id,omitempty"`
	AssetVersionID       string       `json:"asset_version_id,omitempty"`
}
type OriginalRef struct {
	ServiceID  string `json:"service_id"`
	ArtifactID string `json:"artifact_id"`
	VersionID  string `json:"version_id"`
	TaskID     string `json:"task_id,omitempty"`
}
type ContentVersion struct {
	SchemaVersion int `json:"schema_version"`
	ContentRef
	OrganizationID string    `json:"organization_id"`
	SHA256         string    `json:"sha256"`
	Size           int64     `json:"size"`
	MIME           string    `json:"mime"`
	Source         Source    `json:"source"`
	VersionNo      int64     `json:"version_no"`
	CreatedBy      string    `json:"created_by"`
	CreatedAt      time.Time `json:"created_at"`
}
type Access struct {
	WorldDraftID         string `json:"world_draft_id,omitempty"`
	WorldDraftRevisionID string `json:"world_draft_revision_id,omitempty"`
	ProjectID            string `json:"project_id,omitempty"`
	RevisionID           string `json:"project_revision_id,omitempty"`
	AssetID              string `json:"asset_id,omitempty"`
	AssetVersionID       string `json:"asset_version_id,omitempty"`
}
type RetentionOwner struct {
	Kind     string `json:"owner_kind"`
	ID       string `json:"owner_id"`
	CommitID string `json:"commit_id"`
}
type TextWrite struct {
	WriteID string      `json:"write_id"`
	FileID  string      `json:"file_id"`
	Text    string      `json:"text"`
	MIME    string      `json:"mime"`
	Content *ContentRef `json:"content_ref,omitempty"`
}
type BinaryWrite struct {
	WriteID    string
	FileID     string
	Data       []byte
	MIME       string
	SourceKind string
}
type binaryArtifact interface {
	WriteBytes(context.Context, Principal, string, BinaryWrite) (ContentVersion, error)
}
type Artifact interface {
	Write(context.Context, Principal, string, TextWrite) (ContentVersion, error)
	WriteAssetManifest(context.Context, Principal, string, string, TextWrite) (ContentVersion, error)
	Metadata(context.Context, Principal, ContentRef, Access) (ContentVersion, error)
	Read(context.Context, Principal, ContentRef, Access, int64) ([]byte, error)
	Retain(context.Context, Principal, RetentionOwner, []ContentRef) error
}

// AssetResolver must enforce current World grants and return the exact pinned
// asset manifest and files for retention. Missing integration fails closed.
type AssetResolver interface {
	References(context.Context, Principal, AssetRef) ([]ContentRef, error)
	Resolve(context.Context, Principal, AssetRef) (AssetResolution, error)
	Receipt(context.Context, Principal, string, string) (WorldReceipt, error)
}
type AssetResolution struct {
	Refs   []ContentRef         `json:"refs"`
	Grants []coordination.Grant `json:"grants"`
}
type WorldReceipt struct {
	Actor   string       `json:"actor"`
	Hash    string       `json:"request_sha256"`
	State   string       `json:"state"`
	Version string       `json:"version_id"`
	Result  *WorldResult `json:"result,omitempty"`
}
type preparePlan struct {
	FrameMask       *frameMaskPlan          `json:"frame_mask,omitempty"`
	Splice          *splicePlan             `json:"splice,omitempty"`
	ScoreProject    string                  `json:"score_project,omitempty"`
	MVAudio         *mvAudioChange          `json:"mv_audio,omitempty"`
	Export          *exportPlan             `json:"creative_export,omitempty"`
	FilmRehearsal   string                  `json:"film_rehearsal,omitempty"`
	Film            *filmState              `json:"film,omitempty"`
	DirectorTrace   *directorBatch          `json:"director_trace,omitempty"`
	Manifest        Manifest                `json:"manifest"`
	Writes          []TextWrite             `json:"writes"`
	ManifestWriteID string                  `json:"manifest_write_id"`
	ManifestRef     *ContentRef             `json:"manifest_ref,omitempty"`
	Refs            []ContentRef            `json:"refs"`
	Invalidated     []string                `json:"invalidated_selections"`
	Authorization   coordination.Plan       `json:"authorization,omitempty"`
	Operation       *coordination.Operation `json:"operation,omitempty"`
	Review          *reviewPlan             `json:"set_review,omitempty"`
	CharacterReview *characterReviewPlan    `json:"character_review,omitempty"`
	CharacterImport *characterImportPlan    `json:"character_import,omitempty"`
}
