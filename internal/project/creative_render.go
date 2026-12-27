package project

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type frameRate struct{ num, den int }

func (r frameRate) valid() bool {
	switch r.den {
	case 1:
		return r.num == 24 || r.num == 25 || r.num == 30 || r.num == 48 || r.num == 50 || r.num == 60
	case 1001:
		return r.num == 24000 || r.num == 30000 || r.num == 60000
	}
	return false
}
func (r frameRate) maxFrames() int         { return 120 * r.num / r.den }
func (r frameRate) samples(frames int) int { return (frames*48000*r.den + r.num/2) / r.num }
func (r frameRate) String() string         { return fmt.Sprintf("%d/%d", r.num, r.den) }

// Read dimensions before decoding. Fragmented MP4s may not carry nb_frames.
// The finished file must have an independently verifiable frame count.
func probeExport(ctx context.Context, path string) (filmMediaInfo, error) {
	var info filmMediaInfo
	var meta struct {
		Streams []struct {
			Kind          string `json:"codec_type"`
			Width, Height int
			Count         string                   `json:"nb_frames"`
			Side          []struct{ Rotation int } `json:"side_data_list"`
		} `json:"streams"`
	}
	out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-f", "mov", "-show_entries", "stream=codec_type,width,height,nb_frames:stream_side_data=rotation", "-of", "json", path).Output()
	if err != nil || json.Unmarshal(out, &meta) != nil {
		return info, ErrInvalid
	}
	for _, s := range meta.Streams {
		switch s.Kind {
		case "video":
			if info.Width != 0 || s.Width < 2 || s.Height < 2 || s.Width > 1920 || s.Height > 1920 || s.Width*s.Height > 1920*1080 {
				return info, ErrInvalid
			}
			info.Width, info.Height = s.Width, s.Height
			for _, side := range s.Side {
				if side.Rotation%180 != 0 {
					info.Width, info.Height = info.Height, info.Width
				}
			}
			info.Frames, _ = strconv.Atoi(s.Count)
		case "audio":
			info.Audio = true
		}
	}
	if info.Width == 0 {
		return info, ErrInvalid
	}
	return info, nil
}

func exportSize(aspect string, src filmMediaInfo) (int, int) {
	switch aspect {
	case "landscape":
		return 1280, 720
	case "portrait":
		return 720, 1280
	case "square":
		return 1080, 1080
	}
	return src.Width &^ 1, src.Height &^ 1
}

// Source intervals are in the edit time base, not the camera's frame rate.
// Round cumulative audio endpoints so cuts never accumulate a sample per join.
func exportFilters(t exportTimeline, inputs []filmMediaInfo, w, h int, audio bool) string {
	var f, join strings.Builder
	cursor := 0
	for i, c := range t.clips {
		fmt.Fprintf(&f, "[%d:v:0]setpts=PTS-STARTPTS,fps=%s,trim=start_frame=%d:end_frame=%d,setpts=PTS-STARTPTS,scale=%d:%d:force_original_aspect_ratio=decrease:force_divisible_by=2,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1,format=yuv420p[v%d];", i, t.rate, c.In, c.Out, w, h, w, h, i)
		fmt.Fprintf(&join, "[v%d]", i)
		if audio {
			n := t.rate.samples(cursor+c.Out-c.In) - t.rate.samples(cursor)
			if inputs[i].Audio {
				fmt.Fprintf(&f, "[%d:a:0]aresample=48000:async=1:first_pts=0,aformat=channel_layouts=stereo,atrim=start_sample=%d:end_sample=%d,apad=whole_len=%d", i, t.rate.samples(c.In), t.rate.samples(c.Out), n)
			} else {
				f.WriteString("anullsrc=r=48000:cl=stereo")
			}
			fmt.Fprintf(&f, ",atrim=end_sample=%d,asetpts=N/SR/TB[a%d];", n, i)
			fmt.Fprintf(&join, "[a%d]", i)
		}
		cursor += c.Out - c.In
	}
	fmt.Fprintf(&f, "%sconcat=n=%d:v=1:", join.String(), len(t.clips))
	if !audio {
		f.WriteString("a=0[v]")
		return f.String()
	}
	f.WriteString("a=1[v][raw];[raw]asetpts=N/SR/TB")
	if t.music != nil {
		fmt.Fprintf(&f, "[base];[%d:a:0]aresample=48000,aformat=channel_layouts=stereo,asetpts=N/SR/TB[music];[base][music]amix=inputs=2:duration=first:normalize=0", len(inputs))
	}
	fmt.Fprintf(&f, ",atrim=end_sample=%d[a]", t.rate.samples(t.frames))
	return f.String()
}

func renderExport(ctx context.Context, t exportTimeline, aspect string, load func(context.Context, ContentRef, bool) ([]byte, string, error)) ([]byte, filmMediaInfo, error) {
	var empty filmMediaInfo
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "vf-export-")
	if err != nil {
		return nil, empty, ErrDependency
	}
	defer os.RemoveAll(dir)
	args := []string{"-nostdin", "-v", "error", "-xerror", "-filter_complex_threads", "1"}
	paths := map[ContentRef]string{}
	probed := map[ContentRef]filmMediaInfo{}
	var inputs []filmMediaInfo
	total := 0
	audio := t.music != nil
	for i := 0; i < len(t.clips) || i == len(t.clips) && t.music != nil; i++ {
		music := i == len(t.clips)
		ref := exportRef(t.music["content_ref"])
		if !music {
			ref = t.refs[t.clips[i].Take]
		}
		path := paths[ref]
		format := "mov"
		if path == "" {
			b, kind, err := load(ctx, ref, music)
			if err != nil {
				return nil, empty, err
			}
			format = kind
			total += len(b)
			if total > 384<<20 {
				return nil, empty, ErrTooLarge
			}
			path = filepath.Join(dir, strconv.Itoa(i))
			if os.WriteFile(path, b, 0600) != nil {
				return nil, empty, ErrDependency
			}
			if !music {
				info, err := probeExport(ctx, path)
				if err != nil {
					return nil, empty, err
				}
				probed[ref] = info
			}
			paths[ref] = path
		} else if music {
			return nil, empty, ErrInvalid
		}
		if !music {
			inputs = append(inputs, probed[ref])
			audio = audio || probed[ref].Audio
		}
		args = append(args, "-protocol_whitelist", "file", "-f", format, "-threads", "2", "-i", path)
	}
	w, h := exportSize(aspect, inputs[0])
	args = append(args, "-filter_complex", exportFilters(t, inputs, w, h, audio), "-map", "[v]")
	if audio {
		args = append(args, "-map", "[a]", "-c:a", "aac", "-ar", "48000")
	}
	dst := filepath.Join(dir, "film.mp4")
	args = append(args, "-map_metadata", "-1", "-c:v", "libx264", "-preset", "veryfast", "-crf", "18", "-threads", "2", "-pix_fmt", "yuv420p", "-r", t.rate.String(), "-fps_mode", "passthrough", "-movflags", "+faststart", "-fs", strconv.Itoa(filmMediaLimit), dst)
	if err = exec.CommandContext(ctx, "ffmpeg", args...).Run(); err != nil {
		if ctx.Err() != nil {
			return nil, empty, ErrDependency
		}
		return nil, empty, ErrInvalid
	}
	info, err := probeExport(ctx, dst)
	if err != nil || info.Width != w || info.Height != h || info.Frames != t.frames || info.Audio != audio {
		return nil, empty, ErrInvalid
	}
	data, err := os.ReadFile(dst)
	if err != nil {
		return nil, empty, ErrDependency
	}
	if len(data) > filmMediaLimit {
		return nil, empty, ErrTooLarge
	}
	return data, info, nil
}
