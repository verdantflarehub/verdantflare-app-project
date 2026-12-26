//go:build integration

package project

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The project and crew ledger use PostgreSQL. Only Artifact storage is in memory.
func TestCrewInteractiveEditHandoff(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " unavailable")
		}
	}
	ctx := context.Background()
	s := newCrewTestService(t)
	owner := Principal{OrganizationID: newID(), SubjectID: newID(), RequestID: newID()}
	project, err := s.Create(ctx, owner, CreateRequest{CommitID: newID(), Name: "Edit handoff", Category: "image", EntryPath: "brief.md", EntryText: "# Brief"})
	if err != nil {
		t.Fatal(err)
	}
	pid := project.ProjectID
	reader := func() Principal {
		t.Helper()
		p := owner
		p.SubjectID = newID()
		if _, err := s.ChangeMember(ctx, owner, MemberChangeRequest{ProjectID: pid, SubjectID: p.SubjectID, ChangeID: newID(), Role: "reader"}); err != nil {
			t.Fatal(err)
		}
		return p
	}
	maker, collector, cutter := reader(), reader(), reader()
	video := func(color string) *ContentRef {
		t.Helper()
		path := filepath.Join(t.TempDir(), "take.mp4")
		if out, e := exec.Command("ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "color=c="+color+":s=64x48:r=24:d=10", "-c:v", "libx264", "-threads", "1", path).CombinedOutput(); e != nil {
			t.Fatal(e, string(out))
		}
		data, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		a := s.content.(*integrationArtifact)
		ref := ContentRef{id(3), newID(), newID()}
		a.bytes[ref] = data
		a.versions[ref] = ContentVersion{ContentRef: ref, OrganizationID: owner.OrganizationID, Source: Source{Kind: "user_edit", ProjectID: pid}, MIME: "video/mp4", SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), Size: int64(len(data))}
		return &ref
	}
	commit := func(base string, files ...FileUpdate) Result {
		t.Helper()
		r, e := s.Commit(ctx, owner, CommitRequest{ProjectID: pid, ExpectedRevisionID: base, CommitID: newID(), Changes: &Changes{UpsertFiles: &files}})
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	takes := commit(project.RevisionID, FileUpdate{Path: "a.mp4", Role: "candidate", Content: video("red")}, FileUpdate{Path: "b.mp4", Role: "candidate", Content: video("blue")})
	act := func(p Principal, r CrewRequest) crewReceipt {
		t.Helper()
		v, e := s.CrewTask(ctx, p, r)
		if e != nil {
			t.Fatal(r.Action, e)
		}
		return v.(crewReceipt)
	}
	assign := func(w Principal, token string, a CrewAssignment) CrewRequest {
		t.Helper()
		a.Worker = w.SubjectID
		a.Collector = collector.SubjectID
		a.Kind = "crew"
		a.Budget = 60
		a.LeaseSHA = fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
		r := CrewRequest{Action: "dispatch", ProjectID: pid, TaskID: newID(), Event: newID(), Assignment: &a}
		d := act(owner, r)
		task := CrewRequest{ProjectID: pid, TaskID: r.TaskID, Generation: d.Generation, LeaseToken: token}
		claim := task
		claim.Action = "claim"
		claim.Event = newID()
		act(w, claim)
		return task
	}
	source := assign(maker, strings.Repeat("1", 64), CrewAssignment{Revision: takes.RevisionID, Brief: "Supply two takes", Human: true})
	submit := func(x CrewSubmission) string {
		t.Helper()
		r := source
		r.Action = "submit"
		r.Submission = &x
		r.Event = newID()
		act(maker, r)
		return r.Event
	}
	ids := map[string]string{}
	for _, f := range takes.Manifest.Files {
		if f.Role != "candidate" {
			continue
		}
		candidate := submit(CrewSubmission{Kind: "candidate", File: &CrewFile{FileID: f.ID, VersionID: f.Content.VersionID}})
		submit(CrewSubmission{Kind: "qc", Candidate: candidate, Verdict: "pass", Note: "reviewed"})
		ids[f.Path] = candidate
	}
	human := owner
	human.ReviewOrigin = "human_interactive"
	pick := func(path, prev string) CrewRequest {
		r := source
		r.LeaseToken = ""
		r.Action = "select"
		r.Event = newID()
		r.Submission = &CrewSubmission{Kind: "selection", Candidate: ids[path], Previous: prev}
		return r
	}
	first := pick("a.mp4", "")
	act(human, first)
	second := pick("b.mp4", first.Event)
	act(human, second)
	original := act(human, first).Selection
	status := func(w Principal, r CrewRequest) CrewState {
		t.Helper()
		r.Action = "status"
		r.Generation = ""
		v, e := s.CrewTask(ctx, w, r)
		if e != nil {
			t.Fatal(e)
		}
		return v.(map[string]any)["state"].(CrewState)
	}
	current := status(owner, CrewRequest{ProjectID: pid, TaskID: source.TaskID}).Selection
	if original == nil || current == nil || current.Previous != original.Event || current.Event != second.Event {
		t.Fatal("selection history changed")
	}
	input := current.File
	input.Purpose = "selected take"
	edit := assign(cutter, strings.Repeat("2", 64), CrewAssignment{Stage: "editing", TargetKind: "edit", TargetKey: "cut", Brief: "Cut selected take", Revision: current.Revision, Inputs: []CrewFile{input}})
	// Advance the head at the same path before the editor reads the assignment.
	next := video("lime")
	head := commit(takes.RevisionID, FileUpdate{ID: input.FileID, Path: "b.mp4", Role: "candidate", Content: next})
	assigned := status(cutter, edit).Assignment
	if len(assigned.Inputs) != 1 || assigned.Inputs[0] != input || assigned.Revision != takes.RevisionID {
		t.Fatal("editor lost pinned input")
	}
	check := func(p Principal, rev string, fixed CrewFile, channel int) {
		t.Helper()
		opened, e := s.Open(ctx, p, pid, rev)
		if e != nil || opened.RevisionID != rev {
			t.Fatal("open fixed revision", e)
		}
		load := func(_ filmClip) ([]byte, error) {
			for _, f := range opened.Manifest.Files {
				if f.ID == fixed.FileID && f.Content.VersionID == fixed.VersionID {
					return s.cachedRead(ctx, p, f.Content, Access{ProjectID: pid, RevisionID: rev}, MaxManifestBytes)
				}
			}
			return nil, ErrNotFound
		}
		data, info, e := renderFilmCut(ctx, []filmClip{{"take", 0, 180}, {"take", 60, 240}}, load)
		if e != nil || info.Frames != 360 || info.Audio {
			t.Fatal(info, e)
		}
		cmd := exec.Command("ffmpeg", "-v", "error", "-i", "pipe:0", "-vf", "scale=1:1", "-pix_fmt", "rgb24", "-f", "rawvideo", "pipe:1")
		cmd.Stdin = bytes.NewReader(data)
		pixels, e := cmd.Output()
		if e != nil || len(pixels) != 360*3 {
			t.Fatal("decode", e, len(pixels))
		}
		for j, v := range pixels {
			if (j%3 == channel && v < 200) || (j%3 != channel && v > 20) {
				t.Fatalf("wrong version at frame %d, expected channel %d", j/3, channel)
			}
		}
	}
	check(cutter, assigned.Revision, assigned.Inputs[0], 2)
	check(owner, original.Revision, original.File, 0)
	check(cutter, head.RevisionID, CrewFile{FileID: input.FileID, VersionID: next.VersionID}, 1)
}
