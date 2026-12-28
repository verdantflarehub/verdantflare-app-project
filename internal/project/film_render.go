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

// Reserve room for the export and overhead on the 512 MiB scratch volume.
const filmMediaLimit = 64 << 20

type filmMediaInfo struct {
	Width, Height, Frames int
	Audio                 bool
	Samples               int64
}

func probeFilmMedia(ctx context.Context, path string) (filmMediaInfo, error) {
	var info filmMediaInfo
	var meta struct {
		Streams []struct {
			Kind          string `json:"codec_type"`
			Width, Height int
			FPS           string `json:"avg_frame_rate"`
			Count         string `json:"nb_frames"`
			Duration      int64  `json:"duration_ts"`
			TimeBase      string `json:"time_base"`
		} `json:"streams"`
	}
	cmd := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-f", "mov",
		"-show_entries", "stream=codec_type,width,height,avg_frame_rate,nb_frames,duration_ts,time_base", "-of", "json", path)
	data, err := cmd.Output()
	if err != nil {
		return info, ErrDependency
	}
	if json.Unmarshal(data, &meta) != nil {
		return info, ErrInvalid
	}
	for _, stream := range meta.Streams {
		switch stream.Kind {
		case "video":
			if info.Frames != 0 || stream.FPS != "24/1" || stream.Width <= 0 || stream.Height <= 0 || stream.Width > 1920 || stream.Height > 1080 {
				return info, ErrInvalid
			}
			info.Width, info.Height = stream.Width, stream.Height
			info.Frames, err = strconv.Atoi(stream.Count)
			if err != nil || info.Frames < 1 || info.Frames > filmMaxFrames {
				return info, ErrInvalid
			}
		case "audio":
			info.Audio = true
			if stream.TimeBase == "1/48000" {
				info.Samples = stream.Duration
			}
		}
	}
	if info.Frames == 0 {
		return info, ErrInvalid
	}
	return info, nil
}

// Trim by frame number, not by seeking to the preceding keyframe. At 24 fps
// one frame is exactly 2000 samples on the timeline's 48 kHz audio track.
func filmFilters(clips []filmClip, inputs []filmMediaInfo, audio bool) string {
	var filters, labels strings.Builder
	for i, clip := range clips {
		fmt.Fprintf(&filters, "[%d:v:0]trim=start_frame=%d:end_frame=%d,setpts=N/(24*TB),setsar=1[v%d];", i, clip.In, clip.Out, i)
		fmt.Fprintf(&labels, "[v%d]", i)
		if audio {
			samples := (clip.Out - clip.In) * 2000
			if inputs[i].Audio {
				fmt.Fprintf(&filters, "[%d:a:0]aresample=48000:async=1:first_pts=0,aformat=channel_layouts=stereo,atrim=start_sample=%d:end_sample=%d,apad=whole_len=%d", i, clip.In*2000, clip.Out*2000, samples)
			} else {
				filters.WriteString("anullsrc=r=48000:cl=stereo")
			}
			fmt.Fprintf(&filters, ",atrim=end_sample=%d,asetpts=N/SR/TB[a%d];", samples, i)
			fmt.Fprintf(&labels, "[a%d]", i)
		}
	}
	fmt.Fprintf(&filters, "%sconcat=n=%d:v=1:", labels.String(), len(clips))
	if audio {
		filters.WriteString("a=1[v][a]")
	} else {
		filters.WriteString("a=0[v]")
	}
	return filters.String()
}

func renderFilmCut(ctx context.Context, clips []filmClip, load func(filmClip) ([]byte, error)) ([]byte, filmMediaInfo, error) {
	frames, err := cutFrames(clips)
	if err != nil {
		return nil, filmMediaInfo{}, err
	}
	return renderSegments(ctx, clips, frames, false, load)
}

// Only an existing, verified project cut may exceed the source shot limit.
func renderSegments(ctx context.Context, clips []filmClip, frames int, splice bool, load func(filmClip) ([]byte, error)) ([]byte, filmMediaInfo, error) {
	var empty filmMediaInfo
	totalBytes := 0
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "vf-cut-")
	if err != nil {
		return nil, empty, ErrDependency
	}
	defer os.RemoveAll(dir)
	args := []string{"-nostdin", "-v", "error", "-xerror", "-filter_complex_threads", "1"}
	var inputs []filmMediaInfo
	audio := false
	for i, clip := range clips {
		data, err := load(clip)
		if err != nil {
			return nil, empty, err
		}
		totalBytes += len(data)
		if len(data) > filmMediaLimit || totalBytes > 384<<20 {
			return nil, empty, ErrTooLarge
		}
		path := filepath.Join(dir, strconv.Itoa(i)+".mp4")
		if err = os.WriteFile(path, data, 0600); err != nil {
			return nil, empty, ErrDependency
		}
		info, err := probeFilmMedia(ctx, path)
		if err != nil {
			return nil, empty, err
		}
		if splice && clip.Take == "parent" {
			if info.Frames != frames {
				return nil, empty, ErrConflict
			}
		} else if info.Frames > filmMaxSourceFrames {
			return nil, empty, ErrInvalid
		}
		if clip.Out > info.Frames || (i > 0 && (info.Width != inputs[0].Width || info.Height != inputs[0].Height)) {
			return nil, empty, ErrInvalid
		}
		audio = audio || info.Audio
		inputs = append(inputs, info)
		args = append(args, "-protocol_whitelist", "file", "-f", "mov", "-threads", "2", "-i", path)
	}
	args = append(args, "-filter_complex", filmFilters(clips, inputs, audio), "-map", "[v]")
	if audio {
		args = append(args, "-map", "[a]", "-c:a", "aac", "-ar", "48000")
	}
	output := filepath.Join(dir, "film.mp4")
	args = append(args, "-map_metadata", "-1", "-c:v", "libx264", "-preset", "veryfast", "-crf", "18", "-threads", "2", "-pix_fmt", "yuv420p", "-r", "24", "-movflags", "+faststart", "-fs", strconv.Itoa(filmMediaLimit), output)
	if err = exec.CommandContext(ctx, "ffmpeg", args...).Run(); err != nil {
		return nil, empty, ErrDependency
	}
	info, err := probeFilmMedia(ctx, output)
	if err != nil || info.Frames != frames || info.Width != inputs[0].Width || info.Height != inputs[0].Height || info.Audio != audio || (audio && info.Samples != int64(frames)*2000) {
		return nil, empty, ErrDependency
	}
	data, err := os.ReadFile(output)
	if err != nil || len(data) > filmMediaLimit {
		return nil, empty, ErrDependency
	}
	return data, info, nil
}
