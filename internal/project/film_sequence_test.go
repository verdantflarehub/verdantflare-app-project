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

// Use the real shot checks, document schema and edit references. Only the
// storage writes and Video receipts are substituted by in-memory fixtures.
func TestFilmSequence(t *testing.T) {
	for _, lengths := range [][]int{{144, 216}, {120, 120, 120}} {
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
					if err = finishFilmCut(&plan, filmMediaInfo{Width: 1344, Height: 768, Frames: 360}, ContentRef{newID(), newID(), newID()}); err != nil {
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
	for _, clips := range [][]filmClip{{{"red", 1, 145}, {"blue", 4, 220}}, {{"red", 3, 123}, {"green", 7, 127}, {"blue", 0, 120}}} {
		data, info, err := renderFilmCut(context.Background(), clips, load)
		if err != nil || info.Frames != 360 || (len(clips) == 3) != info.Audio {
			t.Fatal(info, err)
		}
		cmd := exec.Command("ffmpeg", "-v", "error", "-i", "pipe:0", "-vf", "scale=1:1", "-pix_fmt", "rgb24", "-f", "rawvideo", "pipe:1")
		cmd.Stdin = bytes.NewReader(data)
		pixels, err := cmd.Output()
		if err != nil || len(pixels) != 3*360 {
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
