package project

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// Issue the receipt from the planned shot before any test mutation.
func testFilmReceipt(t *testing.T, p Principal, op filmApply) string {
	t.Helper()
	shot := *op.Shot
	shot.Frame, shot.Check = filmFrame{}, nil
	plan := filmApply{Action: "rehearse", Project: op.Project, Expected: op.Expected, Operation: newID(), Reason: "固定预期", Shot: &shot}
	data, err := rehearseFilm(p, "test", plan)
	if err != nil {
		t.Fatal(err)
	}
	receipt, _ := data.(map[string]any)["rehearsal_receipt"].(string)
	if receipt == "" {
		t.Fatal("missing receipt")
	}
	return receipt
}

func TestFilmReceiptBoundaries(t *testing.T) {
	p, op, _ := filmExample(t)
	op.Receipt = testFilmReceipt(t, p, op)
	token := op.Receipt
	// Draft-only metadata is deliberately independent of the prior text.
	op.Shot.Duration = 6
	op.Operation = newID()
	op.Reason = "确认首图后送预览"
	op.Shot.Check.State = "A leaf above still water"
	st, err := makeFilm(p, "test", op, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(filmJSON(st), token) || strings.Contains(filmJSON(st), receiptHash(token)) || strings.Contains(st.Request["prompt"].(string), op.Shot.Intent) {
		t.Fatal("rehearsal data leaked")
	}
	again := op
	planned := *op.Shot
	planned.Frame, planned.Check = filmFrame{}, nil
	again.Action, again.Shot = "rehearse", &planned
	if _, err := rehearseFilm(p, "test", again); !errors.Is(err, ErrInvalid) {
		t.Fatal("a rehearsal cannot take a prior receipt", err)
	}
	again.Action, again.Shot, again.Hash = "approve", nil, st.Digest
	if _, err := makeFilm(p, "test", again, &st); !errors.Is(err, ErrConflict) {
		t.Fatal("approval cannot take a rehearsal receipt", err)
	}
	for _, test := range []struct {
		name   string
		change func(*filmApply)
	}{
		{"missing", func(x *filmApply) { x.Receipt = "" }},
		{"digest is not a receipt", func(x *filmApply) { x.Receipt = st.Digest }},
		{"corrupt", func(x *filmApply) { x.Receipt += "0" }},
		{"mode", func(x *filmApply) { x.Shot.Schema = "other" }},
		{"shot", func(x *filmApply) { x.Shot.ShotID = "S02" }},
		{"intent", func(x *filmApply) { x.Shot.Intent = "Changed intent" }},
		{"composition", func(x *filmApply) { x.Shot.Composition = "Two leaves." }},
		{"movement", func(x *filmApply) { x.Shot.Movement = "Slow forward motion." }},
		{"reverse", func(x *filmApply) { x.Shot.Beats[1].Action = "The water stays still." }},
		{"timing", func(x *filmApply) { x.Shot.Beats[0].End++; x.Shot.Beats[1].Start++ }},
		{"duration", func(x *filmApply) { x.Shot.Duration = 7; x.Shot.Beats[1].End = 168 }},
		{"swap", func(x *filmApply) {
			a, b := &x.Shot.Beats[0], &x.Shot.Beats[1]
			a.Action, b.Action = b.Action, a.Action
		}},
		{"reason", func(x *filmApply) { x.Shot.Decisions[0].Reason = "换一份交件" }},
		{"position", func(x *filmApply) { x.Shot.Decisions[0].Field = "movement" }},
		{"beat target", func(x *filmApply) { x.Shot.Decisions[1].Beat = "B1" }},
		{"method", func(x *filmApply) { x.Shot.Decisions = x.Shot.Decisions[1:] }},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, trial, _ := filmExample(t)
			trial.Receipt = token
			test.change(&trial)
			if _, err := makeFilm(p, "test", trial, nil); err == nil {
				t.Fatal("changed input accepted")
			}
		})
	}
	// Refresh the individual method references under the other scope. Only
	// the rehearsal receipt is carried over, isolating its binding.
	for _, name := range []string{"project", "revision", "organization", "actor", "version", "key"} {
		t.Run(name, func(t *testing.T) {
			p, trial, _ := filmExample(t)
			trial.Receipt = token
			key := "test"
			switch name {
			case "project":
				trial.Project = newID()
			case "revision":
				trial.Expected = newID()
			case "organization":
				p.OrganizationID = newID()
			case "actor":
				p.SubjectID = newID()
			case "version":
				used, e := usageFor(key, p, trial)
				if e != nil {
					t.Fatal(e)
				}
				old, e := filmBaseline(p, trial.Project, trial.Expected, "old", *trial.Shot, used)
				if e != nil {
					t.Fatal(e)
				}
				trial.Receipt = filmReceipt(key, p, trial, old)
			case "key":
				key = "other"
			}
			for j, u := range st.Used {
				trial.Shot.Decisions[j].Ref = filmMAC(key, p, trial.Project, trial.Expected, u.Role, u.Hash)
			}
			if _, err := usageFor(key, p, trial); err != nil {
				t.Fatal("bad test setup", err)
			}
			if _, err := makeFilm(p, key, trial, nil); !errors.Is(err, ErrConflict) {
				t.Fatalf("foreign receipt: %v", err)
			}
		})
	}
}

func TestFilmApprovalRechecksOriginal(t *testing.T) {
	p, r, _ := filmExample(t)
	r.Receipt = testFilmReceipt(t, p, r)
	preview, err := makeFilm(p, "test", r, nil)
	if err != nil {
		t.Fatal(err)
	}
	rec := commitRecord{ProjectID: r.Project, CommitID: r.Operation, Actor: p.SubjectID, Revision: newID(), Expected: r.Expected, State: "committed", Plan: preparePlan{Film: &preview, FilmRehearsal: receiptHash(r.Receipt)}}
	check := func(rec commitRecord, state filmState) error {
		return checkFilmDraft(rec, state, p.OrganizationID, rec.Revision)
	}
	if err = check(rec, preview); err != nil {
		t.Fatal(err)
	}
	approved := preview
	approved.Phase, approved.Approval, approved.Attempt = "approved", "同意预览", newID()
	if err = check(rec, approved); err != nil {
		t.Fatal(err)
	}
	altered := rec
	altered.Plan.FilmRehearsal = ""
	if check(altered, approved) == nil {
		t.Fatal("removed receipt became legacy")
	}
	altered.Plan.FilmRehearsal = strings.Repeat("0", 64)
	if check(altered, approved) == nil {
		t.Fatal("ignored prior commitment")
	}
	for _, legacy := range []bool{false, true} {
		if legacy {
			rec.Plan.FilmRehearsal = ""
			preview.Digest = ""
			preview.Digest, err = digest(preview)
			if err != nil {
				t.Fatal(err)
			}
			approved.Digest = preview.Digest
			if check(rec, preview) == nil {
				t.Fatal("new approval on old preview")
			}
			if err := check(rec, approved); err != nil {
				t.Fatal("lost existing approval", err)
			}
		}
		raw, _ := json.Marshal(approved)
		for _, change := range []func(*filmState){
			func(x *filmState) { x.Shot.Beats[1].Action = "Swapped action." },
			func(x *filmState) { x.Shot.Beats[0].End++; x.Shot.Beats[1].Start++ },
			func(x *filmState) { x.Shot.Check.State = "different" },
			func(x *filmState) { x.Request["prompt"] = "different" },
			func(x *filmState) { x.Used[0].Position = "movement" },
		} {
			var st filmState
			if err := json.Unmarshal(raw, &st); err != nil {
				t.Fatal(err)
			}
			change(&st)
			if check(rec, st) == nil {
				t.Fatal("approved input mutated", legacy)
			}
		}
	}
}
