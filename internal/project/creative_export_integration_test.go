//go:build integration

package project

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Render actual synthetic MP4s, including fragmented files without nb_frames.
// No external tasks, account changes, network media or paid services.
func TestCreativeExportMP4(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	run := func(out string, args ...string) []byte {
		t.Helper()
		path := filepath.Join(dir, out)
		if msg, err := exec.CommandContext(t.Context(), "ffmpeg", append([]string{"-nostdin", "-v", "error"}, append(args, path)...)...).CombinedOutput(); err != nil {
			t.Fatalf("sample: %s %v", msg, err)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	a, b, c := ContentRef{newID(), newID(), newID()}, ContentRef{newID(), newID(), newID()}, ContentRef{newID(), newID(), newID()}
	video := run("v.mp4", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=25:duration=3", "-c:v", "libx264", "-bf", "0", "-threads", "1", "-movflags", "frag_keyframe+empty_moov")
	audio := run("av.mp4", "-f", "lavfi", "-i", "color=red:size=180x320:rate=30:duration=3", "-f", "lavfi", "-i", "sine=frequency=500:duration=3", "-c:v", "libx264", "-threads", "1", "-c:a", "aac")
	track := run("track.wav", "-f", "lavfi", "-i", "sine=frequency=300:duration=2")
	for _, test := range []struct {
		name, aspect string
		rate         frameRate
		clips        []filmClip
		mix          bool
		w, h         int
	}{
		{"single", "original", frameRate{25, 1}, []filmClip{{"a", 5, 25}}, false, 320, 180},
		{"repeat", "portrait", frameRate{25, 1}, []filmClip{{"a", 5, 25}, {"a", 40, 65}}, false, 720, 1280},
		{"different rates and audio", "landscape", frameRate{30000, 1001}, []filmClip{{"a", 0, 10}, {"b", 15, 38}}, false, 1280, 720},
		{"soundtrack", "square", frameRate{24, 1}, []filmClip{{"a", 2, 26}}, true, 1080, 1080},
		{"portrait source", "original", frameRate{30, 1}, []filmClip{{"b", 1, 32}}, false, 180, 320},
	} {
		t.Run(test.name, func(t *testing.T) {
			tl := exportTimeline{rate: test.rate, clips: test.clips, refs: map[string]ContentRef{"a": a, "b": b}}
			wantAudio := test.mix
			for _, clip := range tl.clips {
				tl.frames += clip.Out - clip.In
				wantAudio = wantAudio || clip.Take == "b"
			}
			if test.mix {
				tl.music = contentObject{"content_ref": contentObject{"store_id": c.StoreID, "artifact_id": c.ArtifactID, "version_id": c.VersionID}}
			}
			calls := map[ContentRef]int{}
			data, info, err := renderExport(t.Context(), tl, test.aspect, func(_ context.Context, r ContentRef, music bool) ([]byte, string, error) {
				calls[r]++
				if calls[r] != 1 || music != (r == c) {
					t.Fatal("source mismatch")
				}
				if music {
					return track, "wav", nil
				}
				if r == a {
					return video, "mov", nil
				}
				return audio, "mov", nil
			})
			if err != nil || len(data) == 0 || info.Width != test.w || info.Height != test.h || info.Frames != tl.frames || info.Audio != wantAudio {
				t.Fatalf("output %+v %v", info, err)
			}
			path := filepath.Join(dir, "output.mp4")
			if err = os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			rate, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=avg_frame_rate", "-of", "csv=p=0", path).Output()
			if err != nil || strings.TrimSuffix(strings.TrimSuffix(string(rate), "\n"), "\r") != test.rate.String() {
				t.Fatalf("frame rate %q %v", rate, err)
			}
		})
	}
}
