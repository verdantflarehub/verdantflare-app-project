//go:build integration

package project

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

type cutArtifacts struct {
	*integrationArtifact
	exports int
}

func (a *cutArtifacts) WriteBytes(_ context.Context, p Principal, id string, w BinaryWrite) (ContentVersion, error) {
	a.exports++
	ref := ContentRef{newID(), newID(), newID()}
	v := ContentVersion{SchemaVersion: 2, ContentRef: ref, MIME: w.MIME, Size: int64(len(w.Data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(w.Data)), OrganizationID: p.OrganizationID, Source: Source{Kind: "user_edit", ProjectID: id}}
	a.versions[ref], a.bytes[ref] = v, w.Data
	return v, nil
}

// A real MCP request, PostgreSQL revision and FFmpeg export. Video and Artifact
// are fixtures: no model calls and no real project media.
func TestDramaBasicCut(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " unavailable")
		}
	}
	fixture := newPublicationFixture(t)
	drama := objectOf(fixture.root["ai_short_drama"])
	lengths := []int{192, 144, 216, 168, 96, 192}
	var shots []any
	for i := range lengths {
		shots = append(shots, contentObject{"key": fmt.Sprintf("E01-%02d", i+1), "title": "底稿", "review": contentObject{"state": "unreviewed"}})
	}
	drama["episodes"] = []any{contentObject{"key": "E01", "title": "第一集", "scenes": []any{contentObject{"key": "E01-S01", "title": "第一场", "shots": shots}}}}
	drama["deliverables"] = []any{contentObject{"key": "old", "title": "保留前期材料"}}
	f, mem, _, start := setupPublicationSource(t, fixture)
	a := &cutArtifacts{integrationArtifact: mem}
	s := start()
	s.content = a
	w := newEntryWire(t, s)
	p := f.principal
	call := func(tool string, in, out any) {
		t.Helper()
		p.RequestID = newID()
		status, err := w.call(p, "project."+tool, in, true, out)
		if err != nil || status != 200 {
			t.Fatalf("%s: %d %v", tool, status, err)
		}
	}
	var initial filmResult
	pid := f.source.ProjectID
	call("production_read", filmRead{pid}, &initial)
	if initial.Revision != f.source.RevisionID || initial.State != nil {
		t.Fatal("short drama read")
	}
	op := filmApply{Project: pid, Expected: initial.Revision, Operation: newID(), Action: "cut", TargetFrames: 1008, Reason: "六镜保留原声"}
	guide := func(role, q, reason string) *filmDecision {
		t.Helper()
		var answer struct{ Role, Ref string }
		call("skill_guide", filmQuery{Project: pid, Revision: op.Expected, Role: role, Stage: "review", Problem: q}, &answer)
		if answer.Role != role || answer.Ref == "" {
			t.Fatal("missing review method", role)
		}
		return &filmDecision{Role: role, Field: "clips", Reason: reason, Ref: answer.Ref}
	}
	op.Edit = guide("crew-editing", "如何选择动作衔接的剪点，避免剪后动作重复？", "各去掉开头十二帧，以动作落点接下镜")
	op.Director = guide("director-drama", "剪辑时如何让两次揭示各解决一个问题？", "先看清未接水，再切绳子，保留最后松手")
	dir := t.TempDir()
	for i, n := range lengths {
		path := filepath.Join(dir, fmt.Sprint(i)+".mp4")
		cmd := exec.Command("ffmpeg", "-v", "error", "-nostdin", "-f", "lavfi", "-i", fmt.Sprintf("color=c=0x%06x:s=80x48:r=24:d=10", i*20003), "-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=%d:sample_rate=48000:duration=10", 300+100*i), "-c:v", "libx264", "-threads", "1", "-c:a", "aac", path)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		ref := ContentRef{newID(), newID(), newID()}
		a.bytes[ref] = data
		a.versions[ref] = ContentVersion{SchemaVersion: 2, ContentRef: ref, MIME: "video/mp4", Size: int64(len(data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), OrganizationID: p.OrganizationID, Source: Source{Kind: "task_output", ProjectID: pid, ServiceID: "video", RunID: fmt.Sprintf("vec-test-%d", i)}}
		op.DramaClips = append(op.DramaClips, dramaClip{"E01", "E01-S01", fmt.Sprintf("E01-%02d", i+1), "vfa1_" + ref.VersionID, 12, 12 + n})
	}
	reject := func(label string, code int, change func(*filmApply)) {
		t.Helper()
		bad := op
		bad.Operation = newID()
		bad.DramaClips = append([]dramaClip(nil), op.DramaClips...)
		change(&bad)
		p.RequestID = newID()
		status, err := w.call(p, "project.production_apply", bad, true, nil)
		if err != nil || status != code {
			t.Fatalf("%s: got %d want %d: %v", label, status, code, err)
		}
	}
	reject("no director", 400, func(r *filmApply) { r.Director = nil })
	reject("duration", 400, func(r *filmApply) { r.TargetFrames-- })
	reject("not a shot", 409, func(r *filmApply) { r.DramaClips[0].Shot = "missing" })
	reject("duplicate shot", 400, func(r *filmApply) { r.DramaClips[1].Shot = r.DramaClips[0].Shot })
	reject("duplicate version", 400, func(r *filmApply) { r.DramaClips[1].Artifact = r.DramaClips[0].Artifact })
	reject("mixed sources", 400, func(r *filmApply) { r.Clips = []filmClip{{newID(), 0, 72}} })
	reject("media URL", 400, func(r *filmApply) { r.DramaClips[0].Artifact = "https://example.invalid/source.mp4" })
	reject("foreign receipt", 403, func(r *filmApply) { review := *r.Director; review.Ref = r.Edit.Ref; r.Director = &review })
	reject("wrong category", 415, func(r *filmApply) { r.DramaClips = nil; r.Clips = []filmClip{{newID(), 0, 144}, {newID(), 0, 216}} })
	for ref, v := range a.versions {
		if v.Source.Kind != "task_output" {
			continue
		}
		changed := v
		changed.Source.ProjectID = newID()
		a.versions[ref] = changed
		reject("cross-project", 404, func(*filmApply) {})
		changed = v
		changed.Source.ServiceID = "image"
		a.versions[ref] = changed
		reject("not a Video output", 403, func(*filmApply) {})
		a.versions[ref] = v
		break
	}
	if a.exports != 0 {
		t.Fatal("created output despite rejected edit")
	}
	var got, replay, read filmResult
	call("production_apply", op, &got)
	call("production_apply", op, &replay)
	reject("stale revision", 409, func(*filmApply) {})
	reject("changed operation", 409, func(r *filmApply) { r.Operation = op.Operation; r.Reason = "变更后重试" })
	var receipt json.RawMessage
	call("production_read", filmRead{pid}, &receipt)
	var public struct {
		Production struct {
			Cut struct {
				Artifact string `json:"artifact_id"`
			}
		}
	}
	if json.Unmarshal(receipt, &read) != nil || json.Unmarshal(receipt, &public) != nil {
		t.Fatal("invalid cut receipt")
	}
	if read.Revision != got.Revision || replay.Revision != got.Revision || got.Revision == initial.Revision || a.exports != 1 || read.State == nil || read.State.Phase != "cut" {
		t.Fatal("missing or duplicate cut")
	}
	cut := read.State.Cut
	if cut == nil || cut.Frames != 1008 || cut.ID != op.Operation || cut.Director == nil || cut.Director.Role != "director-drama" || cut.Decision.Role != "crew-editing" || len(cut.DramaClips) != 6 {
		t.Fatal("cut receipts")
	}
	// Resolve test bytes from the archived file. The public MCP receipt
	// identifies its fixed version without exposing storage coordinates.
	reopened, err := start().Open(t.Context(), p, pid, "")
	if err != nil {
		t.Fatal(err)
	}
	var output ContentRef
	for _, file := range reopened.Manifest.Files {
		if file.ID == cut.File {
			output = file.Content
		}
	}
	id := public.Production.Cut.Artifact
	if !output.Valid() || (cut.Output == nil && id != "vfa1_"+output.VersionID) || (cut.Output != nil && (id != "" || *cut.Output != output)) {
		t.Fatal("cut version does not match archived file")
	}
	exported := filepath.Join(dir, "playback.mp4")
	if err := os.WriteFile(exported, a.bytes[output], 0600); err != nil {
		t.Fatal(err)
	}
	info, err := probeFilmMedia(t.Context(), exported)
	if err != nil || info.Frames != 1008 || info.Samples != 2016000 {
		t.Fatal(info, err)
	}
	// Count rising zero crossings in an interior second of each clip.
	pcm, err := exec.Command("ffmpeg", "-v", "error", "-i", exported, "-ar", "8000", "-ac", "1", "-f", "s16le", "pipe:1").Output()
	if err != nil || len(pcm) < 42*8000*2 {
		t.Fatal("missing audio", err)
	}
	for i, sec := range []int{0, 8, 14, 23, 30, 34} {
		start := (sec + 1) * 16000
		count := 0
		for j := start; j < start+16000; j += 2 {
			if int16(binary.LittleEndian.Uint16(pcm[j-2:])) <= 0 && int16(binary.LittleEndian.Uint16(pcm[j:])) > 0 {
				count++
			}
		}
		if want := 300 + 100*i; count < want-2 || count > want+2 {
			t.Fatal("audio out of order", i, count)
		}
	}
	var doc, timeline contentObject
	for _, file := range reopened.Manifest.Files {
		switch file.ID {
		case cut.Timeline:
			if json.Unmarshal(a.bytes[file.Content], &timeline) != nil {
				t.Fatal("invalid timeline")
			}
		case reopened.Manifest.DomainDocuments[0].FileID:
			if json.Unmarshal(a.bytes[file.Content], &doc) != nil {
				t.Fatal("invalid content")
			}
		}
	}
	updated := objectOf(doc["ai_short_drama"])
	delivery := uniqueDramaObject(updated["deliverables"], cut.ID)
	if len(listOf(updated["deliverables"])) != 2 || uniqueDramaObject(updated["deliverables"], "old") == nil || filmJSON(updated["episodes"]) != filmJSON(drama["episodes"]) || !hasString(delivery["file_ids"], cut.File) || !hasString(delivery["file_ids"], cut.Timeline) || delivery["delivery_record_file_ids"] != nil || objectOf(delivery["review"])["state"] != "unreviewed" {
		t.Fatal("lost original content or candidate")
	}
	if len(listOf(timeline["items"])) != 6 || timeline["basis_revision_id"] != initial.Revision {
		t.Fatal("missing timeline")
	}
	for i, startFrame := range []int{0, 192, 336, 552, 720, 816} {
		item := objectOf(listOf(timeline["items"])[i])
		if item["timeline_in_frame"] != float64(startFrame) || objectOf(item["source"])["artifact_id"] != op.DramaClips[i].Artifact {
			t.Fatal("wrong timeline", i)
		}
	}
}
