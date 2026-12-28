//go:build integration

package project

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"
)

func TestFrameSelection(t *testing.T) {
	ctx := t.Context()
	f, mem, _, start := setupPublicationSource(t, frameFixture(t))
	s := start()
	storage := &cutArtifacts{integrationArtifact: mem}
	s.content = storage
	p := f.principal
	p.ReviewOrigin = "human_interactive"
	object := "frame/E2/S1/SH003"
	files := f.source.Manifest.Files
	src := files[len(files)-1]
	var raw bytes.Buffer
	if err := png.Encode(&raw, image.NewGray(image.Rect(0, 0, 40, 30))); err != nil {
		t.Fatal(err)
	}
	mem.bytes[src.Content] = raw.Bytes()
	mem.versions[src.Content] = ContentVersion{SchemaVersion: 2, ContentRef: src.Content, MIME: "image/png", Size: int64(raw.Len()), SHA256: fmt.Sprintf("%x", sha256.Sum256(raw.Bytes())), CreatedBy: p.SubjectID, OrganizationID: p.OrganizationID, Source: Source{ProjectID: f.source.ProjectID, Kind: "user_import"}}
	head := f.source.RevisionID
	request := func(ops ...WorkbenchChange) CommitRequest {
		return CommitRequest{ProjectID: f.source.ProjectID, ExpectedRevisionID: head, CommitID: newID(), Changes: &Changes{Workbench: &ops}}
	}
	guide := ContentRef{newID(), newID(), newID()}
	media := "vfa1_" + guide.VersionID
	v := ContentVersion{ContentRef: guide, SchemaVersion: 2, Size: 7, MIME: "image/webp", SHA256: strings.Repeat("a", 64), CreatedBy: p.SubjectID, OrganizationID: p.OrganizationID, Source: Source{ProjectID: f.source.ProjectID, Kind: "user_import"}}
	mem.versions[guide] = v
	mem.bytes[guide] = []byte("webp...")
	uploaded, err := s.DashboardEdit(ctx, p, request(WorkbenchChange{Object: object, Field: "upload", Action: "attach", Value: &media, SHA256: v.SHA256}))
	if err != nil {
		t.Fatal(err)
	}
	head = uploaded.RevisionID
	w, _ := readWorkbench(uploaded.Manifest)
	input := func(region, base string) CommitRequest {
		var ops []WorkbenchChange
		for field, value := range map[string]string{"prompt": "换灯罩", "source": files[0].Content.VersionID, "reference": src.ID, "guide": w[object]["upload"].Value, "region": region} {
			ops = append(ops, WorkbenchChange{Object: object, Field: field, Action: "edit", Value: &value, Base: base})
		}
		return request(ops...)
	}
	for _, bad := range []frameRegion{{40, 30, 0, 0, 0, 2}, {40, 30, 0, 0, 40, 30}, {40, 30, -1, 0, 1, 1}, {40, 30, 38, 20, 3, 2}, {40, 31, 1, 1, 5, 6}, {1 << 30, 1 << 30, 1, 1, 5, 6}} {
		if _, err := s.DashboardEdit(ctx, p, input(filmJSON(bad), "")); !errors.Is(err, ErrInvalid) {
			t.Fatal(bad, err)
		}
	}
	for _, bad := range []string{`{"width":40,"height":30,"w":5,"h":5}`, `{"width":40,"height":30,"x":0,"y":0,"w":2,"h":2,"x":1}`} {
		if _, err := parseFrameRegion(bad); !errors.Is(err, ErrInvalid) {
			t.Fatal("accepted incomplete or duplicate coordinates")
		}
	}
	if storage.exports != 0 {
		t.Fatal("invalid mask written")
	}
	good := input(filmJSON(frameRegion{40, 30, 11, 3, 7, 15}), "")
	got, err := s.DashboardEdit(ctx, p, good)
	if err != nil {
		t.Fatal(err)
	}
	head = got.RevisionID
	if again, e := s.DashboardEdit(ctx, p, good); e != nil || again.RevisionID != head || storage.exports != 1 {
		t.Fatal("duplicate mask", e)
	}
	w, _ = readWorkbench(got.Manifest)
	field := w[object]["mask"]
	if !field.Human || field.Version != good.CommitID || !ValidID(field.FileVersion) {
		t.Fatal("mask not pinned")
	}
	file := got.Manifest.Files[len(got.Manifest.Files)-1]
	if file.ID != field.Value || file.Content.VersionID != field.FileVersion {
		t.Fatal("wrong mask")
	}
	result, err := png.Decode(bytes.NewReader(mem.bytes[file.Content]))
	if err != nil {
		t.Fatal(err)
	}
	gray, ok := result.(*image.Gray)
	if !ok || gray.Bounds() != image.Rect(0, 0, 40, 30) {
		t.Fatal("not a source sized grayscale PNG")
	}
	for y := 0; y < 30; y++ {
		for x := 0; x < 40; x++ {
			var expected uint8
			if x >= 11 && x < 18 && y >= 3 && y < 18 {
				expected = 255
			}
			if gray.GrayAt(x, y).Y != expected {
				t.Fatal("wrong selection", x, y)
			}
		}
	}
	choice := frameRequest{Project: f.source.ProjectID, Expected: head, Commit: newID()}
	choice.Changes.Frame = &frameChoice{object, file.ID, file.Content.VersionID}
	if _, e := s.dashboardFrame(ctx, p, choice); !errors.Is(e, ErrConflict) {
		t.Fatal("mask used as frame", e)
	}
	out, e := s.DashboardEdit(ctx, p, input("", good.CommitID))
	if e != nil {
		t.Fatal(e)
	}
	d := objectOf(f.root["ai_short_drama"])
	frameShot(d, "frame/E1/S1/SH003")["image_file_id"] = file.ID
	if !errors.Is(protectFrameEdits(nil, d, out.Manifest), ErrForbidden) {
		t.Fatal("director reused cleared mask on another shot")
	}
	board, _ := readWorkbench(out.Manifest)
	if board[object]["mask"].Value != "" || storage.exports != 1 || generationInputs("ai_short_drama", board[object]) == generationInputs("ai_short_drama", w[object]) {
		t.Fatal("clear left stale mask")
	}
}
