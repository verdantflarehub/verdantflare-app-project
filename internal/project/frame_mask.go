package project

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"

	"github.com/verdantflarehub/verdantflare-app-project/internal/strictjson"
)

// Only the coordinates are accepted from the page. Derive the mask from the
// pinned source dimensions, using the same write ID on commit recovery.
type frameMaskPlan struct {
	Object string `json:"object"`
	File   string `json:"file"`
}

type frameRegion struct {
	Width  int `json:"width"`
	Height int `json:"height"`
	X      int `json:"x"`
	Y      int `json:"y"`
	W      int `json:"w"`
	H      int `json:"h"`
}

func parseFrameRegion(value string) (frameRegion, error) {
	var r frameRegion
	if strictjson.Decode(strings.NewReader(value), 256, &r) != nil ||
		r.Width <= 0 || r.Height <= 0 || r.Width > (64<<20)/r.Height ||
		r.X < 0 || r.Y < 0 || r.W <= 0 || r.H <= 0 || r.X > r.Width-r.W || r.Y > r.Height-r.H ||
		(r.W == r.Width && r.H == r.Height) {
		return frameRegion{}, ErrInvalid
	}
	return r, nil
}

func frameMaskPNG(data []byte, mime string, r frameRegion) ([]byte, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg") || mime != "image/"+format || cfg.Width != r.Width || cfg.Height != r.Height {
		return nil, ErrInvalid
	}
	gray := image.NewGray(image.Rect(0, 0, cfg.Width, cfg.Height))
	draw.Draw(gray, image.Rect(r.X, r.Y, r.X+r.W, r.Y+r.H), image.NewUniform(color.Gray{Y: 255}), image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, gray); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (s *Service) executeFrameMask(ctx context.Context, p Principal, c *commitRecord) error {
	op := c.Plan.FrameMask
	if op == nil {
		return nil
	}
	writer, ok := s.content.(binaryArtifact)
	if !ok {
		return ErrDependency
	}
	m := &c.Plan.Manifest
	w, err := readWorkbench(*m)
	if err != nil {
		return err
	}
	row := w[op.Object]
	region, err := parseFrameRegion(row["region"].Value)
	if err != nil {
		return err
	}
	ref := row["reference"]
	var source ContentRef
	for _, f := range m.Files {
		if f.ID == ref.Value && f.Content.VersionID == ref.FileVersion {
			source = f.Content
		}
	}
	if !source.Valid() {
		return ErrInvalid
	}
	access := Access{ProjectID: c.ProjectID, RevisionID: c.Expected}
	v, err := s.content.Metadata(ctx, p, source, access)
	if err != nil {
		return err
	}
	if v.OrganizationID != p.OrganizationID || v.ContentRef != source || v.Source.ProjectID != c.ProjectID {
		return ErrForbidden
	}
	if v.Size <= 0 || v.Size > 64<<20 {
		return ErrTooLarge
	}
	data, err := s.content.Read(ctx, p, source, access, 64<<20)
	if err != nil {
		return err
	}
	if int64(len(data)) != v.Size || !checkedHash(data, v.SHA256) {
		return ErrDependency
	}
	mask, err := frameMaskPNG(data, v.MIME, region)
	if err != nil {
		return err
	}
	saved, err := writer.WriteBytes(ctx, p, c.ProjectID, BinaryWrite{WriteID: op.File, FileID: op.File, Data: mask, MIME: "image/png"})
	if err != nil {
		return err
	}
	if !saved.ContentRef.Valid() || saved.OrganizationID != p.OrganizationID || saved.Source.ProjectID != c.ProjectID ||
		saved.Source.Kind != "user_edit" || saved.MIME != "image/png" || saved.Size != int64(len(mask)) || !checkedHash(mask, saved.SHA256) {
		return ErrDependency
	}
	m.Files = append(m.Files, File{ID: op.File, Path: "workbench/mask/" + op.File + ".png", Role: "mask", Content: saved.ContentRef})
	row["mask"] = workField{workValue: workValue{Value: op.File, FileVersion: saved.VersionID}, Human: true, Version: c.CommitID}
	m.Extensions[workbenchKey], err = json.Marshal(w)
	if err != nil {
		return err
	}
	c.Plan.FrameMask = nil
	// Use the persisted JSONB field order for the raw workbench extension.
	// The archived manifest and revision projection must have identical digests.
	if err := s.savePlan(ctx, p, *c); err != nil {
		return err
	}
	savedPlan, err := loadCommit(ctx, s.db, p.OrganizationID, c.ProjectID, c.CommitID)
	if err != nil {
		return err
	}
	c.Plan = savedPlan.Plan
	return nil
}
