package project

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestCrewReviewEvidence(t *testing.T) {
	now := time.Unix(1800000000, 0)
	actor := Principal{OrganizationID: id(1), SubjectID: id(2)}
	r := CrewRequest{ProjectID: id(3), TaskID: id(4), Event: id(5), Generation: id(6)}
	sel := CrewSelection{Previous: id(7), Candidate: id(8), QC: id(9), File: CrewFile{FileID: id(10), VersionID: id(11)}}
	claim := crewReview{Organization: actor.OrganizationID, Project: r.ProjectID, Task: r.TaskID, Generation: r.Generation,
		Event: r.Event, Previous: sel.Previous, Candidate: sel.Candidate, QC: sel.QC, File: sel.File.FileID, Version: sel.File.VersionID,
		Recorder: actor.SubjectID, Decider: id(12), Conversation: "session-1", Presentation: "show-a", Reply: "reply-a",
		ReplyDigest: strings.Repeat("a", 64), Expires: now.Unix() + 60}
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	s := new(Service)
	if s.ConfigureCrewReview("invalid") == nil {
		t.Fatal("invalid host configuration accepted")
	}
	if err = s.ConfigureCrewReview(base64.StdEncoding.EncodeToString(pub)); err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding
	sign := func(v crewReview) string {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		body := enc.EncodeToString(raw)
		return body + "." + enc.EncodeToString(ed25519.Sign(key, []byte(crewReviewPrefix+body)))
	}
	verify := func(proof string) error { out := sel; return s.verifyCrewReview(proof, actor, r, &out, now) }
	proof := sign(claim)
	if err = verify(proof); err != nil {
		t.Fatal(err)
	}
	if verify("e30."+strings.Split(proof, ".")[1]) == nil {
		t.Fatal("accepted changed payload")
	}
	for name, mutate := range map[string]func(*crewReview){
		"event":          func(v *crewReview) { v.Event = newID() },
		"previous":       func(v *crewReview) { v.Previous = "" },
		"generation":     func(v *crewReview) { v.Generation = newID() },
		"organization":   func(v *crewReview) { v.Organization = newID() },
		"task":           func(v *crewReview) { v.Task = newID() },
		"candidate":      func(v *crewReview) { v.Candidate = newID() },
		"expired":        func(v *crewReview) { v.Expires = now.Unix() },
		"empty session":  func(v *crewReview) { v.Conversation = " " },
		"self reply":     func(v *crewReview) { v.Reply = v.Presentation },
		"missing digest": func(v *crewReview) { v.ReplyDigest = "" },
	} {
		t.Run(name, func(t *testing.T) {
			v := claim
			mutate(&v)
			if verify(sign(v)) == nil {
				t.Fatal("wrong context accepted")
			}
		})
	}
}
