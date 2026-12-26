package project

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

const maxPersonalAudio = 2 << 20

type personalAudioInput struct {
	Commit   string `json:"commit_id"`
	Revision string `json:"expected_revision_id"`
	Kind     string `json:"kind"`
	MediaID  string `json:"artifact_id"`
	SHA      string `json:"sha256"`
	Label    string `json:"label,omitempty"`
	Engine   string `json:"engine,omitempty"`
	Model    string `json:"model_manifest_sha256,omitempty"`
}

// Preserve the original commit digest and internal manifest representation.
type personalAudio struct {
	Commit   string     `json:"commit_id"`
	Revision string     `json:"expected_revision_id"`
	Kind     string     `json:"kind"`
	Ref      ContentRef `json:"content_ref"`
	SHA      string     `json:"sha256"`
	Label    string     `json:"label,omitempty"`
	Engine   string     `json:"engine,omitempty"`
	Model    string     `json:"model_manifest_sha256,omitempty"`
}

func (in personalAudioInput) audio() (personalAudio, bool) {
	return in.validate(false)
}
func (in personalAudioInput) validate(quote bool) (personalAudio, bool) {
	version, ok := strings.CutPrefix(in.MediaID, "vfa1_")
	a := personalAudio{Commit: in.Commit, Revision: in.Revision, Kind: in.Kind, SHA: in.SHA, Label: in.Label, Engine: in.Engine, Model: in.Model}
	if quote && a.Commit == "" {
		return a, ok && ValidID(version) && a.validMetadata()
	}
	return a, ok && ValidID(version) && a.valid()
}

func (a personalAudio) valid() bool {
	return ValidID(a.Commit) && a.validMetadata()
}
func (a personalAudio) validMetadata() bool {
	digestOK := func(d string) bool { return len(d) == 64 && strings.Trim(d, "0123456789abcdef") == "" }
	if !ValidID(a.Revision) || !digestOK(a.SHA) {
		return false
	}
	if a.Kind == "emotion" {
		return a.Label == "" && a.Engine == "" && a.Model == ""
	}
	return a.Kind == "voice" && validText(a.Label) && utf8.RuneCountInString(a.Label) <= 64 &&
		(a.Engine == "indextts2" || a.Engine == "cosyvoice3") && digestOK(a.Model) && strings.Trim(a.Model, "0") != ""
}

// Require uncompressed mono PCM, with a whole number of samples and a bounded duration.
func validPersonalWAV(b []byte) bool {
	le := binary.LittleEndian
	if len(b) < 44 || len(b) > maxPersonalAudio || string(b[:4]) != "RIFF" || int(le.Uint32(b[4:])) != len(b)-8 || string(b[8:12]) != "WAVE" {
		return false
	}
	rate, width, n := 0, 0, 0
	for b = b[12:]; len(b) > 0; {
		if len(b) < 8 {
			return false
		}
		size := int(le.Uint32(b[4:]))
		if size > len(b)-8 || size+(size%2) > len(b)-8 {
			return false
		}
		switch string(b[:4]) {
		case "fmt ":
			if rate != 0 || size < 16 || le.Uint16(b[8:]) != 1 || le.Uint16(b[10:]) != 1 {
				return false
			}
			rate = int(le.Uint32(b[12:]))
			switch rate {
			case 16000, 22050, 24000, 44100, 48000:
			default:
				return false
			}
			bits := int(le.Uint16(b[22:]))
			if bits != 16 && bits != 24 {
				return false
			}
			width = bits / 8
			if int(le.Uint16(b[20:])) != width || int(le.Uint32(b[16:])) != rate*width {
				return false
			}
		case "data":
			if rate == 0 || n != 0 || size == 0 || size%width != 0 {
				return false
			}
			n = size / width
		}
		b = b[8+size+size%2:]
	}
	return rate > 0 && n >= rate*3 && n <= rate*15
}

func (a personalAudio) updates() []FileUpdate {
	path := "speech/emotions/" + a.Commit + ".wav"
	files := []FileUpdate{{Path: path, Role: "reference", Content: &a.Ref}}
	if a.Kind == "emotion" {
		return files
	}
	id := "v-" + a.Commit
	dir := "speech/voices/" + id + "/"
	files[0].Path = dir + "reference.wav"
	body, _ := json.Marshal(map[string]any{
		"schema_version": 1, "voice_id": id, "engine": a.Engine, "label": a.Label, "model_manifest_sha256": a.Model,
		"reference":       map[string]any{"content_ref": a.Ref, "sha256": a.SHA},
		"candidate_state": "candidate", "listening_review": "pending",
	})
	text := string(body)
	return append(files, FileUpdate{Path: dir + "profile.json", Role: "metadata", MIME: "application/json", Text: &text})
}

func (s *Service) registerPersonalAudio(ctx context.Context, p Principal, in personalAudioInput) (creationSpaceResult, error) {
	var empty creationSpaceResult
	if !s.creationEnabled {
		return empty, ErrNotReady
	}
	a, ok := in.audio()
	if !ok {
		return empty, ErrInvalid
	}
	space, err := findCreationSpace(ctx, s.db, p)
	if err != nil {
		return empty, err
	}
	if !space.ready {
		return empty, ErrNotReady
	}
	resolver, ok := s.content.(interface {
		ResolveDeliveryMedia(context.Context, Principal, string, string) (ContentVersion, error)
	})
	if !ok {
		return empty, ErrDependency
	}
	v, err := resolver.ResolveDeliveryMedia(ctx, p, space.project, in.MediaID)
	if err != nil {
		return empty, err
	}
	if v.SchemaVersion != 2 || !v.ContentRef.Valid() || "vfa1_"+v.VersionID != in.MediaID || v.SHA256 != a.SHA || v.Size <= 0 || v.Size > maxPersonalAudio || v.MIME != "audio/wav" || v.CreatedBy != p.SubjectID || v.OrganizationID != p.OrganizationID || v.Source != (Source{Kind: "user_import", ProjectID: space.project}) {
		return empty, ErrForbidden
	}
	a.Ref = v.ContentRef
	raw, err := s.content.Read(ctx, p, a.Ref, Access{}, maxPersonalAudio)
	if err != nil {
		return empty, err
	}
	sum := sha256.Sum256(raw)
	if int64(len(raw)) != v.Size || hex.EncodeToString(sum[:]) != a.SHA || !validPersonalWAV(raw) {
		return empty, ErrInvalid
	}
	files := a.updates()
	req := CommitRequest{ProjectID: space.project, CommitID: a.Commit, ExpectedRevisionID: a.Revision, Changes: &Changes{UpsertFiles: &files}}
	_, err = s.commitPrepared(ctx, p, req, a, false, func(prev Manifest, req CommitRequest) (preparePlan, error) {
		count := 0
		for _, f := range prev.Files {
			if strings.HasPrefix(f.Path, "speech/voices/") && strings.HasSuffix(f.Path, "/profile.json") {
				count++
			}
			if f.Path == files[0].Path || f.Content == a.Ref {
				return preparePlan{}, ErrConflict
			}
		}
		if a.Kind == "voice" && count >= 64 {
			return preparePlan{}, ErrConflict
		}
		return changed(prev, req)
	})
	if err != nil {
		return empty, err
	}
	return creationSpaceResult{State: "ready", ProjectID: space.project}, nil
}
