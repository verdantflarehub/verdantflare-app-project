package project

import (
	"fmt"
	"strings"
)

// A sequence is an explicit opt-in. The shot compiler and the Video service
// still receive exactly one independently approved shot at a time.
type filmSequence struct {
	Script      string      `json:"script"`
	Preparation string      `json:"preparation"`
	Shots       []filmBoard `json:"shots"`
}

type filmBoard struct {
	ID          string `json:"shot_id"`
	Description string `json:"description"`
	Frames      int    `json:"frames"`
}

type filmTake struct {
	Shot string     `json:"shot_id"`
	Key  string     `json:"take_key"`
	Task string     `json:"task_id"`
	File string     `json:"file_id"`
	Ref  ContentRef `json:"content_ref"`
}

const (
	filmMaxClips        = 12
	filmMaxFrames       = 120 * 24
	filmMaxSourceFrames = 16 * 24
	filmMaxSegment      = 15 * 24
)

func (seq *filmSequence) valid() bool {
	if seq == nil || !validText(seq.Script) || !validText(seq.Preparation) || len(seq.Shots) < 2 || len(seq.Shots) > filmMaxClips {
		return false
	}
	frames := 0
	seen := map[string]bool{}
	for _, board := range seq.Shots {
		path := PathKey(board.ID)
		if !filmKey.MatchString(board.ID) || PortablePath("Production/"+board.ID+"/Shot.yaml") != nil || seen[path] || !validText(board.Description) || board.Frames < 1 || board.Frames > filmMaxSegment {
			return false
		}
		seen[path] = true
		frames += board.Frames
	}
	return frames <= filmMaxFrames
}

func (op filmApply) validPayload() bool {
	if op.Action != "cut" && (op.Director != nil || op.TargetFrames != 0 || op.DramaClips != nil) {
		return false
	}
	switch op.Action {
	case "sequence", "cut":
		if op.Parent != "" || op.Shot != nil || op.Receipt != "" || op.Hash != "" {
			return false
		}
		if op.Action == "sequence" {
			return op.Sequence.valid() && op.Clips == nil && op.Edit == nil
		}
		if op.Sequence != nil || op.Edit == nil || (op.Clips == nil) == (op.DramaClips == nil) {
			return false
		}
		n := len(op.Clips) + len(op.DramaClips)
		return n >= 2 && n <= filmMaxClips && op.TargetFrames >= 0 && op.TargetFrames <= filmMaxFrames
	default:
		return op.Sequence == nil && op.Clips == nil && op.Edit == nil
	}
}

func (st *filmState) checkNextShot(op filmApply) error {
	if st == nil {
		if op.Parent != "" {
			return ErrInvalid
		}
		return nil
	}
	if st.Shot.ShotID == op.Shot.ShotID {
		if op.Parent != st.Draft || st.Shot.Frame != op.Shot.Frame || (st.Phase != "preview" && st.Phase != "archived" && st.Phase != "failed") {
			return ErrConflict
		}
		return nil
	}
	if st.Sequence == nil || op.Parent != "" || (st.Phase != "planned" && st.Phase != "archived") {
		return ErrConflict
	}
	index := 0
	if st.Phase == "archived" {
		for index < len(st.Sequence.Shots) && st.Sequence.Shots[index].ID != st.Shot.ShotID {
			index++
		}
		index++
	}
	if index >= len(st.Sequence.Shots) || st.Sequence.Shots[index].ID != op.Shot.ShotID {
		return ErrConflict
	}
	if st.Phase == "archived" && (st.Shot.Frame.Ref == op.Shot.Frame.Ref || st.Shot.Frame.Artifact == op.Shot.Frame.Artifact || st.Shot.Frame.Hash == op.Shot.Frame.Hash) {
		return ErrConflict
	}
	return nil
}

func (seq *filmSequence) files() []FileUpdate {
	var script strings.Builder
	script.WriteString(seq.Script + "\n")
	for _, b := range seq.Shots {
		fmt.Fprintf(&script, "\n%s · %d 帧\n%s\n", b.ID, b.Frames, b.Description)
	}
	text := script.String()
	return []FileUpdate{
		{Path: "Production/script.txt", Role: "script", Text: &text, MIME: "text/plain"},
		{Path: "Production/preparation.txt", Role: "reference", Text: &seq.Preparation, MIME: "text/plain"},
	}
}

func (seq *filmSequence) populate(creative contentObject, files []File) {
	brief := objectOf(creative["brief"])
	brief["goal"] = seq.Script
	for _, f := range files {
		switch f.Path {
		case "Production/script.txt":
			brief["file_id"] = f.ID
		case "Production/preparation.txt":
			brief["constraints_file_id"] = f.ID
		}
	}
	var shots, keys []any
	for _, b := range seq.Shots {
		shots = append(shots, contentObject{"key": b.ID, "planned_frames": b.Frames, "script_file_id": brief["file_id"], "take_keys": []any{}})
		keys = append(keys, b.ID)
	}
	creative["shots"] = shots
	creative["sequences"] = []any{contentObject{"key": "main", "shot_keys": keys}}
}
