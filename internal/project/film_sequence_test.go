package project

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPublicFilmUnfinishedCut(t *testing.T) {
	ref := ContentRef{StoreID: newID(), ArtifactID: newID(), VersionID: newID()}
	state := &filmState{
		Media:   &ref,
		Takes:   []filmTake{{Ref: ContentRef{VersionID: newID()}}},
		Cut:     &filmCut{ID: newID()},
		Request: map[string]any{"references": map[string]any{"import_id": newID()}},
	}
	raw, err := json.Marshal(filmResult{State: state})
	if err != nil {
		t.Fatal(err)
	}
	public := publicFilmResponse(raw)
	if bytes.Count(public, []byte(`"artifact_id"`)) != 1 || !bytes.Contains(public, []byte("vfa1_"+ref.VersionID)) ||
		bytes.Contains(public, []byte(state.Takes[0].Ref.VersionID)) || bytes.Contains(public, []byte(`"references"`)) ||
		!bytes.Contains(public, []byte(state.Cut.ID)) {
		t.Fatal("incomplete media must not inherit an ID or retain old references")
	}
}

// Use the real shot checks, document schema and edit references. Only the
// storage writes and Video receipts are substituted by in-memory fixtures.
func TestFilmSequence(t *testing.T) {
	for _, lengths := range [][]int{{144, 216}, {120, 120, 120}, {192, 144, 216, 168, 96, 192}} {
		t.Run(fmt.Sprint(lengths), func(t *testing.T) {
			p, base, m := filmExample(t)
			seq := &filmSequence{Script: "水接触白贝后退去", Preparation: "白贝、黑石，水线自左上向右下"}
			for i, n := range lengths {
				seq.Shots = append(seq.Shots, filmBoard{fmt.Sprintf("S%02d", i+1), "记录水线变化", n})
			}
			var doc contentObject
			var docID string
			var prior *filmState
			save := func(st filmState) {
				t.Helper()
				req := CommitRequest{ProjectID: base.Project, ExpectedRevisionID: base.Expected, CommitID: newID()}
				var before contentObject
				if docID != "" {
					if json.Unmarshal([]byte(filmJSON(objectOf(doc["creative_video"]))), &before) != nil {
						t.Fatal("invalid input")
					}
				}
				plan, err := filmPlan(m, req, st, doc, docID)
				if err != nil {
					t.Fatal(st.Phase, err)
				}
				if st.Phase == "cut" {
					if err = finishFilmCut(&plan, filmMediaInfo{Width: 1344, Height: 768, Frames: st.Cut.Frames}, ContentRef{newID(), newID(), newID()}); err != nil {
						t.Fatal(err)
					}
				}
				m = plan.Manifest
				docID = m.DomainDocuments[0].FileID
				for _, w := range plan.Writes {
					for i, f := range m.Files {
						if f.ID == w.FileID {
							m.Files[i].Content = ContentRef{newID(), newID(), newID()}
						}
					}
					if w.FileID == docID {
						doc = nil
						if json.Unmarshal([]byte(w.Text), &doc) != nil {
							t.Fatal("invalid domain document")
						}
					}
				}
				if err = m.Validate(); err != nil {
					t.Fatal(st.Phase, err)
				}
				if before != nil {
					if err = creativeHistory(before, objectOf(doc["creative_video"])); err != nil {
						t.Fatal(st.Phase, err)
					}
				}
				prior = plan.Film
			}
			op := filmApply{Project: base.Project, Expected: base.Expected, Operation: newID(), Reason: "双镜计划", Action: "sequence", Sequence: seq}
			planned, err := makeFilm(p, "test", op, nil)
			if err != nil {
				t.Fatal(err)
			}
			save(planned)
			for i, b := range seq.Shots {
				_, r, _ := filmExample(t)
				r.Operation = newID()
				r.Shot.ShotID = b.ID
				r.Shot.Frame.Ref.VersionID = newID()
				r.Shot.Frame.Hash = strings.Repeat(fmt.Sprint(i+1), 64)
				r.Shot.Frame.Artifact = "art_" + b.ID
				r.Shot.Frame.Image = "imgtask-" + b.ID
				r.Shot.Duration = b.Frames / 24
				r.Shot.Beats[1].End = b.Frames
				r.Receipt = testFilmReceipt(t, p, r)
				wrong := *r.Shot
				wrong.ShotID = "FUTURE"
				if prior.checkNextShot(filmApply{Shot: &wrong}) == nil {
					t.Fatal("accepted out-of-order shot")
				}
				if i > 0 {
					wrong = *r.Shot
					wrong.Frame = prior.Shot.Frame
					if prior.checkNextShot(filmApply{Shot: &wrong}) == nil {
						t.Fatal("previous image reused")
					}
				}
				st, e := makeFilm(p, "test", r, prior)
				if e != nil {
					t.Fatal(b.ID, e)
				}
				save(st)
				approved, e := makeFilm(p, "test", filmApply{Project: r.Project, Expected: r.Expected, Operation: newID(), Action: "approve", Reason: "确认首帧", Hash: prior.Digest}, prior)
				if e != nil {
					t.Fatal(e)
				}
				save(approved)
				approved.Task = "vec-" + b.ID
				approved.Phase = "submitted"
				save(approved)
				approved.Media = &ContentRef{newID(), newID(), newID()}
				approved.Phase = "archived"
				save(approved)
			}
			op.Action, op.Sequence, op.Operation = "cut", nil, newID()
			guide, err := filmAnswer(p, filmQuery{Project: op.Project, Revision: op.Expected, Stage: "review", Role: "crew-editing", Problem: "如何选择动作衔接的剪点，避免剪后动作重复？"}, "test")
			if err != nil {
				t.Fatal(err)
			}
			ref, _ := guide.(map[string]any)["ref"].(string)
			if ref == "" {
				t.Fatal("missing edit method")
			}
			op.Edit = &filmDecision{Role: "crew-editing", Field: "clips", Reason: "在首次接触切入近景", Ref: ref}
			for i, n := range lengths {
				op.Clips = append(op.Clips, filmClip{prior.Takes[i].Key, 0, n})
			}
			if len(lengths) == 6 {
				if _, e := makeFilm(p, "test", op, prior); e == nil {
					t.Fatal("accepted unreviewed sequence")
				}
				op.TargetFrames = 1008
				review := base.Shot.Decisions[0]
				review.Field, review.Reason = "clips", "先看到落点，再切到岸边。"
				op.Director = &review
				op.Clips[0], op.Clips[3] = op.Clips[3], op.Clips[0]
				stale := op
				stale.Director = op.Edit
				if _, e := makeFilm(p, "test", stale, prior); e == nil {
					t.Fatal("accepted self review")
				}
			}
			wrong := op
			wrong.Clips = append([]filmClip{}, op.Clips...)
			wrong.Clips[0].Take = wrong.Clips[1].Take
			if _, e := makeFilm(p, "test", wrong, prior); e == nil {
				t.Fatal("substituted source")
			}
			wrong = op
			wrong.Expected = newID()
			if _, e := makeFilm(p, "test", wrong, prior); e == nil {
				t.Fatal("outdated edit decision")
			}
			st, err := makeFilm(p, "test", op, prior)
			if err != nil {
				t.Fatal(err)
			}
			save(st)
			cr := objectOf(doc["creative_video"])
			if len(listOf(cr["rights"])) != len(lengths) || len(listOf(cr["takes"])) != len(lengths) || len(listOf(cr["packages"])) != 1 || prior.Cut.Output == nil {
				t.Fatal("incomplete archive")
			}
			if err = creativeNewEditTakes(cr, nil); err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(filmResult{Project: op.Project, Revision: op.Expected, State: prior})
			if err != nil {
				t.Fatal(err)
			}
			public := publicFilmResponse(raw)
			if bytes.Contains(public, []byte(`"content_ref"`)) || bytes.Contains(public, []byte(`"store_id"`)) {
				t.Fatal("internal media reference in public production")
			}
			var result struct {
				Production struct {
					Takes []map[string]any
					Cut   map[string]any
				}
			}
			if json.Unmarshal(public, &result) != nil || len(result.Production.Takes) != len(prior.Takes) {
				t.Fatal("missing public takes")
			}
			for i, take := range prior.Takes {
				got := result.Production.Takes[i]
				if got["artifact_id"] != "vfa1_"+take.Ref.VersionID || got["file_id"] != take.File || got["take_key"] != take.Key || got["shot_id"] != take.Shot {
					t.Fatalf("wrong public take %d", i)
				}
			}
			cut := result.Production.Cut
			if cut["artifact_id"] != "vfa1_"+prior.Cut.Output.VersionID || cut["file_id"] != prior.Cut.File || cut["timeline_file_id"] != prior.Cut.Timeline {
				t.Fatal("wrong public cut")
			}
			if _, e := makeFilm(p, "test", op, prior); e == nil {
				t.Fatal("reopened finished cut")
			}
		})
	}
}

// Offline codec regression uses small synthetic colour frames, never user media.
func TestFilmHardCut(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " unavailable")
		}
	}
	dir := t.TempDir()
	load := func(c filmClip) ([]byte, error) {
		return os.ReadFile(filepath.Join(dir, c.Take+".mp4"))
	}
	for _, color := range []string{"blue", "green", "red"} {
		args := []string{"-nostdin", "-v", "error", "-f", "lavfi", "-i", "color=c=" + color + ":s=64x48:r=24:d=10"}
		if color == "green" {
			args = append(args, "-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo:d=10", "-c:a", "aac")
		}
		args = append(args, "-c:v", "libx264", "-threads", "1", filepath.Join(dir, color+".mp4"))
		if out, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	for _, clips := range [][]filmClip{{{"red", 1, 145}, {"blue", 4, 220}}, {{"red", 3, 123}, {"green", 7, 127}, {"blue", 0, 120}}, {{"green", 12, 204}, {"red", 12, 156}, {"blue", 12, 228}, {"red", 12, 180}, {"green", 12, 108}, {"blue", 12, 204}}} {
		data, info, err := renderFilmCut(context.Background(), clips, load)
		want := 360
		if len(clips) == 6 {
			want = 1008
		}
		if err != nil || info.Frames != want || (len(clips) >= 3) != info.Audio || (info.Audio && info.Samples != int64(want)*2000) {
			t.Fatal(info, err)
		}
		cmd := exec.Command("ffmpeg", "-v", "error", "-i", "pipe:0", "-vf", "scale=1:1", "-pix_fmt", "rgb24", "-f", "rawvideo", "pipe:1")
		cmd.Stdin = bytes.NewReader(data)
		pixels, err := cmd.Output()
		if err != nil || len(pixels) != 3*want {
			t.Fatal("decode", err, len(pixels))
		}
		offset := 0
		for _, clip := range clips {
			channel := map[string]int{"red": 0, "green": 1, "blue": 2}[clip.Take]
			for j := clip.In; j < clip.Out; j++ {
				if pixels[3*offset+channel] < 100 {
					t.Fatal("wrong frame", offset)
				}
				offset++
			}
		}
	}
	if _, _, err := renderFilmCut(context.Background(), []filmClip{{"red", 0, 144}, {"blue", 25, 241}}, load); err == nil {
		t.Fatal("short source")
	}
}

func TestCutBoundsAndSelection(t *testing.T) {
	var clips []filmClip
	for i := 0; i < 12; i++ {
		clips = append(clips, filmClip{newID(), 12, 252})
	}
	if frames, err := cutFrames(clips); err != nil || frames != 2880 {
		t.Fatal("120s", frames, err)
	}
	clips[0].Out++
	for _, bad := range [][]filmClip{clips, append(clips, filmClip{newID(), 0, 1}), clips[:1], {{"a", 0, 361}, {"b", 0, 2}}, {{"a", 360, 385}, {"b", 0, 1}}, {{"a", -1, 2}, {"b", 1, 2}}, {{"a", 1, 1}, {"b", 1, 2}}} {
		if _, err := cutFrames(bad); err == nil {
			t.Fatal("invalid frames", bad)
		}
	}
	file := File{ID: newID(), Role: "video", Content: ContentRef{newID(), newID(), newID()}}
	m := Manifest{Files: []File{file}}
	c := dramaClip{Episode: "E", Scene: "C", Shot: "S"}
	shot := contentObject{"result_file_ids": []any{file.ID}, "selected_result_file_id": file.ID}
	owners := map[string]contentObject{"episodes/E/scenes/C/shots/S": shot, "episodes/E/scenes/C/shots/T": {}}
	if got, e := dramaSource(owners, c, m, file.Content, ""); e != nil || got != file.ID {
		t.Fatal("lost pinned selection")
	}
	if _, e := dramaSource(owners, c, m, ContentRef{newID(), newID(), newID()}, ""); e == nil {
		t.Fatal("replaced selection")
	}
	if _, e := dramaSource(owners, c, m, file.Content, newID()); e == nil {
		t.Fatal("conflicting decisions")
	}
	delete(shot, "selected_result_file_id")
	if _, e := dramaSource(owners, c, m, file.Content, ""); e == nil {
		t.Fatal("cut a pending take without a selection")
	}
	shot["selected_result_file_id"] = file.ID
	shot["review"] = contentObject{"state": "in_review"}
	if _, e := dramaSource(owners, c, m, file.Content, ""); e == nil {
		t.Fatal("cut while under review")
	}
	delete(shot, "review")
	other := c
	other.Shot = "T"
	if _, e := dramaSource(owners, other, m, file.Content, ""); e == nil {
		t.Fatal("reassigned bound source")
	}
	shot["versions"] = []any{contentObject{"review": contentObject{"state": "rejected"}, "file_refs": []any{contentObject{"purpose": "video", "file_id": file.ID}}}}
	if _, e := dramaSource(owners, c, m, file.Content, ""); e == nil {
		t.Fatal("used rejected source")
	}
}
