package project

import (
	"strings"
	"testing"
)

func TestDirectorTraceProjection(t *testing.T) {
	const hash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	ev := `{"shot":"D06","take":"r1","step":"adopted","role":"crew-acting","plan_sha256":"` + hash + `","method_sha256":"` + hash + `"}`
	wrap := func(s string) string { return `{"version":"0.1.6","events":[` + s + `]}` }
	body := wrap(ev)
	files := []FileUpdate{{Path: traceDir + id(1) + ".json", Text: &body}}
	r := CommitRequest{CommitID: id(1), Changes: &Changes{UpsertFiles: &files}}
	data, err := readDirectorBatch(Manifest{}, r)
	if err != nil || data == nil || len(data.Events) != 1 || data.Events[0].Shot != "D06" {
		t.Fatal("missing trace", err)
	}
	if _, err = readDirectorBatch(Manifest{Files: []File{{Path: files[0].Path}}}, r); err == nil {
		t.Fatal("existing file reused")
	}
	for _, bad := range []string{wrap(ev + "," + ev), wrap(""), strings.Replace(wrap(ev), "adopted", "submitted", 1), strings.Replace(wrap(ev), "D06", "../D06", 1), strings.Replace(wrap(ev), `"take"`, `"prompt":"x","take"`, 1), strings.Replace(wrap(ev), `"shot"`, `"shot":"D12","shot"`, 1), wrap(strings.Repeat(ev+",", 32) + ev)} {
		body = bad
		if _, err = readDirectorBatch(Manifest{}, r); err == nil {
			t.Error("malformed trace accepted")
		}
	}
	files[0].Path = "ordinary/file.json"
	if b, err := readDirectorBatch(Manifest{}, r); err != nil || b != nil {
		t.Error("ordinary file misclassified")
	}
	files[0].Path = traceDir + id(2) + ".json"
	body = wrap(ev)
	if _, err = readDirectorBatch(Manifest{}, r); err == nil {
		t.Error("wrong commit")
	}
}
func TestDirectorTraceStages(t *testing.T) {
	h := strings.Repeat("b", 64)
	e := directorEvent{Shot: "D12", Take: "r1", Role: "crew-shot", Step: "submitted", Plan: h, Request: h, Task: "vec-001"}
	if !e.valid() {
		t.Fatal("submission")
	}
	e.Step = "reviewed"
	if e.valid() {
		t.Fatal("missing outcome")
	}
	e.Outcome = "partial"
	if !e.valid() {
		t.Fatal("partial review")
	}
	e.Step = "recommended"
	if e.valid() {
		t.Fatal("recommendation cannot claim execution")
	}
}
