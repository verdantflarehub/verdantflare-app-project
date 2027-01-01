package project

import (
	"encoding/json"
	"testing"
)

func TestWorkbenchProtection(t *testing.T) {
	m := Manifest{Category: "creative_video", SchemaVersion: 1, Kind: "project", ProjectID: newID(), Name: "片", Status: "draft", EntryDocumentID: newID(), Selections: []Selection{}, DomainDocuments: []DomainDocument{}, AssetRefs: []AssetRef{}, RunRefs: []RunRef{}}
	m.Files = []File{{ID: m.EntryDocumentID, Path: "brief.md", Role: "review", Content: ContentRef{newID(), newID(), newID()}}}
	read := func() workField {
		t.Helper()
		w, err := readWorkbench(m)
		if err != nil {
			t.Fatal(err)
		}
		return w["shot/SH003"]["lighting"]
	}
	op := func(human bool, want error, ops ...WorkbenchChange) string {
		t.Helper()
		id := newID()
		plan, err := prepareWorkbench(human)(m, CommitRequest{CommitID: id, Changes: &Changes{Workbench: &ops}})
		if err != want {
			t.Fatalf("got %v want %v", err, want)
		}
		if err == nil {
			m = plan.Manifest
		}
		return id
	}
	value := "保留灯光"
	c := WorkbenchChange{Object: "shot/SH003", Field: "lighting", Action: "edit", Value: &value}
	op(false, ErrForbidden, c)
	c.Base = op(true, nil, c)
	value = "熄灯"
	c.Action = "draft"
	op(false, ErrConflict, c)
	c.Action = "suggest"
	c.Reason = "接戏"
	c.Impact = "本镜"
	suggestion := op(false, nil, c)
	if f := read(); !f.Human || f.Value != "保留灯光" || len(f.Suggestions) != 1 {
		t.Fatal(f)
	}
	choice := WorkbenchChange{Object: c.Object, Field: c.Field, Base: c.Base, Suggestion: suggestion, Action: "adopt"}
	op(false, ErrForbidden, choice)
	other := WorkbenchChange{Object: "shot/SH004", Field: "lighting", Action: "edit", Value: &value}
	op(true, nil, other)
	c.Base = op(true, nil, choice)
	if f := read(); f.Value != "熄灯" || len(f.Suggestions) > 0 || !f.Human {
		t.Fatal(f)
	}
	value = "开灯"
	choice.Suggestion = op(false, nil, c)
	value = ""
	edit := WorkbenchChange{Object: c.Object, Field: c.Field, Base: c.Base, Action: "edit", Value: &value}
	choice.Base = op(true, nil, edit)
	op(true, ErrConflict, choice)
	op(false, ErrConflict, c)
	if f := read(); f.Value != "" || !f.Human {
		t.Fatal(f)
	}
	choice.Action = "keep"
	op(true, nil, choice)
	other.Action = "draft"
	other.Base = choice.Base
	op(false, ErrConflict, other)
	old := m
	old.Extensions = nil
	plan, e := changed(m, CommitRequest{Manifest: &old})
	if e != nil || len(plan.Manifest.Extensions[workbenchKey]) == 0 {
		t.Fatal("old client lost workbench", e)
	}
	old.Extensions = map[string]json.RawMessage{workbenchKey: json.RawMessage("{}")}
	if _, e = changed(m, CommitRequest{Manifest: &old}); e != ErrForbidden {
		t.Fatal("manifest override", e)
	}
	edit.Field = "reference"
	edit.Base = ""
	value = newID()
	op(true, ErrInvalid, edit)
	value = m.EntryDocumentID
	op(true, ErrInvalid, edit, edit)
	op(true, nil, edit)
	w, _ := readWorkbench(m)
	if w[c.Object]["reference"].FileVersion != m.Files[0].Content.VersionID {
		t.Fatal("floating reference")
	}
}

func TestWorkbenchFormsAndSources(t *testing.T) {
	count := 0
	for category, formats := range productionFormats {
		for _, form := range formats {
			req := CreateRequest{CommitID: newID(), Category: category, ProductionFormat: form, EntryPath: "review.md", Name: form}
			plan, e := initial(req, newID())
			if e != nil {
				t.Fatal(category, form, e)
			}
			if string(plan.Manifest.Extensions[productionFormatKey]) != `"`+form+`"` {
				t.Fatal("missing format", form)
			}
			req.Category = "character"
			if _, e = initial(req, newID()); e != ErrInvalid {
				t.Fatal("invalid pair", form)
			}
			count++
		}
	}
	if count != 18 {
		t.Fatal(count)
	}
	m := Manifest{ProjectID: newID(), Category: "script", Extensions: map[string]json.RawMessage{}}
	source := &SourceWork{ProjectID: m.ProjectID, RevisionID: newID(), Object: "main"}
	req := CreateRequest{SourceWork: source, Category: "ai_short_drama"}
	body := "开场。选中的两句。结尾。"
	version := newID()
	row := map[string]workField{"prompt": {workValue: workValue{Value: body}, Version: version}}
	data := workbench{"main": row}
	assertSource := func(want error) {
		t.Helper()
		m.Extensions[workbenchKey], _ = json.Marshal(data)
		if got := validateSourceWork(m, req); got != want {
			t.Fatalf("source %v, want %v", got, want)
		}
	}
	assertSource(ErrConflict)
	row["final"] = workField{Human: true, Version: newID(), workValue: workValue{Value: version}}
	assertSource(nil)
	var r rewriteRequest
	r.Target.Kind = "script_polish"
	r.Target.Key = "main"
	r.Target.Excerpt = "选中的两句。"
	if text, e := scriptSource(data, r); e != nil || text != `{"body":"选中的两句。"}` {
		t.Fatal(e, text)
	}
	r.Target.Excerpt = "另一稿"
	if _, e := scriptSource(data, r); e != ErrConflict {
		t.Fatal("excerpt not in draft", e)
	}
	row["prompt"] = workField{workValue: workValue{Value: body}, Version: newID()}
	assertSource(ErrConflict)
	m.Category = "music"
	req.Category = "creative_video"
	req.ProductionFormat = "mv"
	f := File{ID: newID(), Content: ContentRef{newID(), newID(), newID()}}
	m.Files = []File{f}
	row["selected"] = workField{Human: true, Version: newID(), workValue: workValue{Value: f.ID, FileVersion: f.Content.VersionID}}
	assertSource(nil)
	if e := checkWorkbenchFiles(m, m, nil); e != nil {
		t.Fatal(e)
	}
	if e := checkWorkbenchFiles(m, m, map[string]bool{f.ID: true}); e != ErrConflict {
		t.Fatal("replaced pinned audio", e)
	}
	req.ProductionFormat = "dance"
	assertSource(ErrInvalid)
	req.ProductionFormat = "mv"
	m.Files[0].Content.VersionID = newID()
	assertSource(ErrConflict)
	if e := checkWorkbenchFiles(m, m, nil); e != ErrConflict {
		t.Fatal("floating audio", e)
	}
}

func TestWorkbenchKeepSuppressesOnlyTheSameAlternativeOnThisDraft(t *testing.T) {
	m := Manifest{}
	base := newID()
	f := workField{Version: base, Human: true, workValue: workValue{Value: "风灯保持亮着"}}
	suggest := func(text, reason string) string {
		t.Helper()
		id := newID()
		op := WorkbenchChange{Object: "shot/SH003", Field: "lighting", Base: f.Version, Action: "suggest", Value: &text, Reason: reason, Impact: "接点"}
		if err := f.apply(m, op, id, false); err != nil {
			t.Fatal(err)
		}
		return id
	}
	first := suggest("熄灯", "接戏")
	suggest("熄灯", "重新排本场")
	second := suggest("调暗", "过渡")
	if len(f.Suggestions) != 2 {
		t.Fatal("duplicate pending choice", f)
	}
	choice := WorkbenchChange{Object: "shot/SH003", Field: "lighting", Base: base, Action: "keep", Suggestion: first}
	if err := f.apply(m, choice, newID(), true); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	f = workField{}
	if err = json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	suggest("熄灯", "另一轮建议")
	if f.Value != "风灯保持亮着" || f.Version != base || len(f.Suggestions) != 1 || f.Suggestions[0].ID != second {
		t.Fatal("keeping a choice changed the draft or repeated the proposal", f)
	}
	choice.Action = "adopt"
	choice.Suggestion = second
	if err = f.apply(m, choice, newID(), true); err != nil {
		t.Fatal(err)
	}
	suggest("熄灯", "新稿")
	if f.Value != "调暗" || len(f.Suggestions) != 1 || f.Suggestions[0].Base != f.Version {
		t.Fatal(f)
	}
	choice.Base = f.Version
	choice.Action = "keep"
	choice.Suggestion = f.Suggestions[0].ID
	if err = f.apply(m, choice, newID(), true); err != nil {
		t.Fatal(err)
	}
	updated := "露刀后再停一拍"
	if err = f.apply(m, WorkbenchChange{Object: "shot/SH003", Field: "lighting", Base: f.Version, Action: "edit", Value: &updated}, newID(), true); err != nil {
		t.Fatal(err)
	}
	suggest("熄灯", "重新考虑")
	if len(f.Suggestions) != 1 || f.Value != updated {
		t.Fatal(f)
	}
}

func TestMVBriefKeepsFixedHandoff(t *testing.T) {
	track := SourceWork{ProjectID: newID(), RevisionID: newID(), Object: "song/two"}
	raw, err := json.Marshal(track)
	if err != nil {
		t.Fatal(err)
	}
	selected := workField{Human: true, Version: newID(), workValue: workValue{Value: newID(), FileVersion: newID()}}
	board := workbench{track.Object: {"selected": selected}}
	payload, err := json.Marshal(board)
	if err != nil {
		t.Fatal(err)
	}
	origin := Manifest{Category: "music", ProjectID: track.ProjectID, Extensions: map[string]json.RawMessage{workbenchKey: payload}}
	source := contentObject{"kind": "project_file", "project_id": track.ProjectID, "revision_id": track.RevisionID,
		"file_id": selected.Value, "content_ref": contentObject{"version_id": selected.FileVersion}}
	if err := matchHandoffAudio(raw, source, origin); err != nil {
		t.Fatal(err)
	}
	for k, v := range (contentObject{"project_id": newID(), "revision_id": newID(), "file_id": newID(), "content_ref": contentObject{"version_id": newID()}}) {
		old := source[k]
		source[k] = v
		if err := matchHandoffAudio(raw, source, origin); err == nil {
			t.Fatal("substituted", k)
		}
		source[k] = old
	}
	film := Manifest{Category: "creative_video", Extensions: map[string]json.RawMessage{sourceWorkKey: raw}}
	for _, alt := range []contentObject{nil, {"kind": "world_asset"}} {
		if err := new(Service).checkCreativeMusicSource(t.Context(), Principal{}, film, alt, false); err == nil {
			t.Fatal("cleared or replaced handoff")
		}
	}
}

func TestImportedMVTrackIsIndependentFromImageReferences(t *testing.T) {
	entry, track, picture := newID(), newID(), newID()
	m := Manifest{Category: "creative_video", SchemaVersion: 1, Kind: "project", ProjectID: newID(), Name: "作品", Status: "draft", EntryDocumentID: entry, Selections: []Selection{}, DomainDocuments: []DomainDocument{}, AssetRefs: []AssetRef{}, RunRefs: []RunRef{}, Extensions: map[string]json.RawMessage{productionFormatKey: json.RawMessage(`"mv"`)}}
	m.Files = []File{
		{ID: entry, Path: "review.md", Role: "review", Content: ContentRef{newID(), newID(), newID()}},
		{ID: track, Path: "master.wav", Role: "reference", Content: ContentRef{newID(), newID(), newID()}},
		{ID: picture, Path: "frame.png", Role: "reference", Content: ContentRef{newID(), newID(), newID()}},
	}
	apply := func(human bool, object string, value string, action string) error {
		ops := []WorkbenchChange{{Object: object, Field: "reference", Value: &value, Action: action}}
		plan, err := prepareWorkbench(human)(m, CommitRequest{CommitID: newID(), Changes: &Changes{Workbench: &ops}})
		if err == nil {
			m = plan.Manifest
		}
		return err
	}
	if apply(false, mvAudioObject, track, "draft") != ErrForbidden {
		t.Fatal("machine replaced MV music")
	}
	if err := apply(true, "main", picture, "edit"); err != nil {
		t.Fatal(err)
	}
	if err := apply(true, mvAudioObject, track, "edit"); err != nil {
		t.Fatal(err)
	}
	got, err := importedTrack(m)
	if err != nil || got.FileVersion != m.Files[1].Content.VersionID || got.Value != track {
		t.Fatal(err, got)
	}
	w, _ := readWorkbench(m)
	if w["main"]["reference"].Value != picture {
		t.Fatal("loss of frame reference")
	}
	if apply(true, mvAudioObject, picture, "edit") != ErrForbidden {
		t.Fatal("ordinary save overwrote audio")
	}
	if checkWorkbenchFiles(m, m, map[string]bool{track: true}) != ErrConflict {
		t.Fatal("track changed")
	}
	if err := new(Service).checkCreativeMusicSource(t.Context(), Principal{}, m, nil, false); err == nil {
		t.Fatal("brief cleared imported audio")
	}
	m.Extensions[sourceWorkKey] = json.RawMessage(`{}`)
	if _, err := importedTrack(m); err != ErrConflict {
		t.Fatal("two active MV sources")
	}
}

func TestWorkbenchPreviewSelectionFollowsOriginalShotInputs(t *testing.T) {
	object := "shot/SH003"
	m := Manifest{Category: "ai_short_drama", SchemaVersion: 1, Kind: "project", ProjectID: newID(), Name: "短剧", Status: "draft", EntryDocumentID: newID(), Selections: []Selection{}, DomainDocuments: []DomainDocument{}, AssetRefs: []AssetRef{}, RunRefs: []RunRef{}}
	a, b := newID(), newID()
	files := []File{
		{ID: m.EntryDocumentID, Path: "brief.md", Role: "review", Content: ContentRef{newID(), newID(), newID()}},
		{ID: a, Path: "a.mp4", Role: "review", Content: ContentRef{newID(), newID(), newID()}},
		{ID: b, Path: "workbench/candidate/b.mp4", Role: "candidate", Content: ContentRef{newID(), newID(), newID()}},
	}
	m.Files = files
	row := map[string]workField{
		"prompt":   {Version: newID(), Human: true, workValue: workValue{Value: "雨夜"}},
		"selected": {Version: newID(), Human: true, workValue: workValue{Value: a, FileVersion: files[1].Content.VersionID}},
		"lighting": {Version: newID(), Human: true, workValue: workValue{Value: "保留亮灯"}},
	}
	w := workbench{object: row, "shot/SH004": {}}
	choice := workField{workValue: workValue{Value: b, FileVersion: files[2].Content.VersionID}}
	if previewSelectable(m, w, object, choice) {
		t.Fatal("legacy result without inputs was selectable")
	}
	stamp := generationInputs(m.Category, row)
	if stamp != row["prompt"].Version+"||"+row["selected"].Version+"|||||"+row["lighting"].Version+"||" {
		t.Fatal("different UI and service field order", stamp)
	}
	row["generation"] = workField{Version: newID(), Human: true, CandidateInputs: map[string]string{choice.FileVersion: stamp}}
	w["shot/SH004"]["lighting"] = workField{Version: newID()}
	selection := WorkbenchChange{Object: object, Field: "selected", Action: "edit", Base: row["selected"].Version, Value: &b}
	check := func(want error, ops ...WorkbenchChange) {
		t.Helper()
		raw, _ := json.Marshal(w)
		m.Extensions = map[string]json.RawMessage{workbenchKey: raw}
		plan, err := prepareWorkbench(true)(m, CommitRequest{CommitID: newID(), Changes: &Changes{Workbench: &ops}})
		if err != want {
			t.Fatalf("got %v want %v", err, want)
		}
		if err == nil {
			next, _ := readWorkbench(plan.Manifest)
			if next[object]["selected"].Value != b {
				t.Fatal("selection lost")
			}
		}
	}
	check(nil, selection)
	if previewSelectable(m, w, "shot/SH004", choice) {
		t.Fatal("another shot could select this take")
	}
	next := "提前灭灯"
	check(ErrConflict, selection, WorkbenchChange{Object: object, Field: "lighting", Base: row["lighting"].Version, Action: "edit", Value: &next})
	row["lighting"] = workField{Version: newID(), Human: true, workValue: workValue{Value: next}}
	check(ErrConflict, selection)
	proposal := workSuggestion{ID: newID(), Base: selection.Base, Reason: "对比", Impact: "本镜", workValue: choice.workValue}
	prior := row["selected"]
	prior.Suggestions = []workSuggestion{proposal}
	row["selected"] = prior
	check(ErrConflict, WorkbenchChange{Object: object, Field: "selected", Base: selection.Base, Action: "adopt", Suggestion: proposal.ID})
	if row["selected"].Value != a {
		t.Fatal("lost selected take")
	}
}

func TestPreviewSwitchRequiresVerifiedSiblings(t *testing.T) {
	a, b := newID(), newID()
	files := []File{{ID: newID(), Content: ContentRef{newID(), newID(), a}}, {ID: newID(), Content: ContentRef{newID(), newID(), b}}}
	m := Manifest{Category: "image", Files: files}
	row := map[string]workField{"prompt": {Version: newID()}, "reference": {Version: newID()}}
	board := workbench{"main": row}
	stamp := previewInputsFor(m, row)
	selected := workField{Version: newID(), Human: true, workValue: workValue{Value: files[0].ID, FileVersion: a}}
	row["selected"] = selected
	g := workField{Human: true, Version: newID(), CandidateInputs: map[string]string{a: stamp, b: stamp}, VerifiedOutputs: []string{a, b}}
	choice := workField{workValue: workValue{Value: files[1].ID, FileVersion: b}}
	check := func(want bool) {
		t.Helper()
		row["generation"] = g
		if previewSelectable(m, board, "main", choice) != want {
			t.Fatalf("selectable should be %t", want)
		}
	}
	check(true)
	for _, ids := range [][]string{nil, {a}, {b}} {
		g.VerifiedOutputs = ids
		check(false)
	}
	g.VerifiedOutputs = []string{a, b}
	g.CandidateInputs[a] = "other"
	check(false)
	g.CandidateInputs[a] = stamp
	row["selected"] = workField{Human: true, Version: newID()}
	check(false)
	row["selected"] = selected
	files[0].Content.VersionID = newID()
	check(false)
	files[0].Content.VersionID = a
	row["reference"] = workField{Version: newID()}
	check(false)
}

func TestPreviewReceiptReadsFixedInputs(t *testing.T) {
	parent, rev, version := newID(), newID(), newID()
	media := "vfa1_" + newID()
	op := WorkbenchChange{Object: "main", Field: "candidate", Action: "attach", Value: &media, TaskID: "generation-1", SHA256: "output-sha"}
	row := map[string]workField{"prompt": {Version: version, workValue: workValue{Value: "prompt"}}}
	manifest := func(data map[string]workField) Manifest {
		raw, _ := json.Marshal(workbench{"main": data})
		return Manifest{Category: "image", Extensions: map[string]json.RawMessage{workbenchKey: raw}}
	}
	source := manifest(row)
	versions := generationInputs("image", row)
	receipt := map[string]any{"taskId": op.TaskID, "revision": parent, "versions": versions, "status": "succeeded", "outputs": []map[string]string{{"artifactId": media, "sha256": op.SHA256}}}
	lookup := func(id string) (Manifest, error) {
		if id == parent {
			return source, nil
		}
		if id != rev {
			return Manifest{}, ErrNotFound
		}
		raw, _ := json.Marshal(receipt)
		return manifest(map[string]workField{
			"prompt":     {Version: newID(), workValue: workValue{Value: "changed"}},
			"generation": {Human: true, Version: newID(), workValue: workValue{Value: string(raw)}},
		}), nil
	}
	src := Source{Kind: "task_output", ServiceID: "image", RunID: op.TaskID}
	stamp, err := resolvePreviewInputs(rev, op, src, lookup)
	if err != nil || stamp != versions {
		t.Fatal("did not archive late result under original inputs", stamp, err)
	}
	for k, v := range map[string]any{"taskId": "another", "status": "running", "versions": "spoof", "revision": rev, "outputs": []map[string]string{{"artifactId": media, "sha256": "different"}}} {
		old := receipt[k]
		receipt[k] = v
		if _, e := resolvePreviewInputs(rev, op, src, lookup); e != ErrConflict {
			t.Fatal(k, e)
		}
		receipt[k] = old
	}
}

func TestWorkbenchOrderOrigin(t *testing.T) {
	const suffix = "0123456789abcdef0123456789abcdef"
	for _, provider := range []string{"image", "video"} {
		task := "imgtask-0123456789abcdef"
		if provider == "video" {
			task = "video_task_" + suffix
		}
		order := provider + "_order_" + suffix
		receipt := previewReceipt{Task: task, Order: order}
		src := Source{Kind: "task_output", ServiceID: provider, RunID: order, TaskID: newID()}
		if !receipt.matchesSource(src) {
			t.Fatal(provider, "did not match order")
		}
		for _, bad := range []previewReceipt{{Task: task}, {Task: task, Order: provider + "_order_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}, {Task: order, Order: order}, {Task: "unrelated", Order: order}} {
			if bad.matchesSource(src) {
				t.Fatal(provider, "accepted wrong receipt")
			}
		}
		src.ServiceID = "music"
		if receipt.matchesSource(src) {
			t.Fatal("wrong service")
		}
		src.ServiceID = provider
		src.Kind = "user_import"
		if receipt.matchesSource(src) {
			t.Fatal("wrong source kind")
		}
		src.Kind = "task_output"
		src.RunID = task
		if receipt.matchesSource(src) {
			t.Fatal("order mismatch fell back to task id")
		}
		receipt.Order = ""
		if !receipt.matchesSource(src) {
			t.Fatal("legacy task")
		}
	}
}

func TestRequestedPlanUsesProjectFormat(t *testing.T) {
	for format, want := range map[string]string{
		"dance": "director-dance", "ad": "director-commercial", "mv": "director-mv", "talk": "director-explainer",
		"short_drama": "director-drama", "short_film": "director-film", "film": "director-film", "series": "director-film",
	} {
		q := filmQuery{Stage: "plan", Problem: "舞者从广告牌前经过，拉远后才看见队伍。", productionFormat: format}
		result, err := filmAnswer(Principal{}, q, "test")
		if err != nil || result.(map[string]any)["director"] != want {
			t.Fatalf("%s: %v %v", format, result, err)
		}
	}
	q := filmQuery{Stage: "plan", Problem: "请广告总导演安排舞者动作", productionFormat: "dance"}
	if projectPlanDirector(q) != "director-commercial" {
		t.Fatal("explicit request lost")
	}
	q.productionFormat = ""
	q.Problem = "舞蹈镜头，最后才发现整支队伍"
	if projectPlanDirector(q) != "director-dance" {
		t.Fatal("legacy project routing lost")
	}
}

func TestFirstShotDecision(t *testing.T) {
	for _, tc := range []struct{ category, a, b, other string }{
		{"creative_video", "shot/SH003", "shot/SH002", ""},
		{"ai_short_drama", "shot/E2/S1/SH003", "shot/E2/S1/SH002", "shot/E1/S1/SH003"},
	} {
		t.Run(tc.category, func(t *testing.T) {
			m := Manifest{Category: tc.category, SchemaVersion: 1, Kind: "project", ProjectID: newID(), Name: "片", Status: "draft", EntryDocumentID: newID(), Selections: []Selection{}, DomainDocuments: []DomainDocument{}, AssetRefs: []AssetRef{}, RunRefs: []RunRef{}}
			m.Files = []File{{ID: m.EntryDocumentID, Path: "brief.md", Role: "review", Content: ContentRef{newID(), newID(), newID()}}}
			apply := func(human bool, want error, ops ...WorkbenchChange) string {
				t.Helper()
				id := newID()
				plan, err := prepareWorkbench(human)(m, CommitRequest{CommitID: id, Changes: &Changes{Workbench: &ops}})
				if err != want {
					t.Fatalf("got %v want %v", err, want)
				}
				if err == nil {
					m = plan.Manifest
				}
				return id
			}
			one, none, bad := "1", "", "yes"
			first := WorkbenchChange{Object: tc.a, Field: "first", Action: "edit", Value: &one}
			if tc.other != "" {
				copy := first
				copy.Object = tc.other
				apply(true, nil, copy)
			}
			second := WorkbenchChange{Object: tc.b, Field: "first", Action: "draft", Value: &bad}
			apply(false, ErrInvalid, second)
			second.Value = &one
			apply(false, ErrConflict, WorkbenchChange{Object: tc.a, Field: "first", Action: "draft", Value: &one}, second)
			first.Base = apply(true, nil, first)
			apply(false, ErrConflict, second)
			second.Action = "edit"
			second.Value = &none
			second.Base = apply(true, nil, second)
			second.Action = "suggest"
			second.Reason = "接戏"
			second.Impact = "替换首拍"
			second.Value = &bad
			apply(false, ErrInvalid, second)
			second.Value = &one
			suggestion := apply(false, nil, second)
			choose := WorkbenchChange{Object: tc.b, Field: "first", Action: "adopt", Suggestion: suggestion, Base: second.Base}
			apply(true, ErrConflict, choose)
			first.Value = &none
			stale := first
			stale.Base = newID()
			apply(true, ErrConflict, choose, stale)
			version := apply(true, nil, choose, first)
			w, _ := readWorkbench(m)
			if w[tc.a]["first"].Value != "" || w[tc.b]["first"].Value != "1" || w[tc.b]["first"].Version != version || w[tc.a]["first"].Version != version || !w[tc.b]["first"].Human {
				t.Fatal("incomplete swap")
			}
			if tc.other != "" && w[tc.other]["first"].Value != "1" {
				t.Fatal("changed another scene")
			}
			first.Base = version
			first.Value = &one
			second.Base = version
			second.Action = "edit"
			second.Reason = ""
			second.Impact = ""
			second.Value = &none
			apply(true, nil, second, first)
		})
	}
}

func TestShotOriginalIsPinnedAndDoesNotChangeInputs(t *testing.T) {
	for category, object := range map[string]string{"creative_video": "shot/S2", "video": "board/S2", "ai_short_drama": "shot/E/C/S2"} {
		t.Run(category, func(t *testing.T) {
			m := Manifest{Category: category, SchemaVersion: 1, Kind: "project", ProjectID: newID(), Name: "试片", Status: "draft", EntryDocumentID: newID(), Selections: []Selection{}, DomainDocuments: []DomainDocument{}, AssetRefs: []AssetRef{}, RunRefs: []RunRef{}}
			m.Files = []File{{ID: m.EntryDocumentID, Path: "brief.md", Role: "review", Content: ContentRef{newID(), newID(), newID()}}}
			for _, path := range []string{"one.mp4", "two.mp4"} {
				m.Files = append(m.Files, File{ID: newID(), Path: path, Role: "video", Content: ContentRef{newID(), newID(), newID()}})
			}
			first, second := m.Files[1], m.Files[2]
			row := map[string]workField{"reference": {Human: true, Version: newID(), workValue: workValue{Value: m.EntryDocumentID, FileVersion: m.Files[0].Content.VersionID}}}
			raw, _ := json.Marshal(workbench{object: row})
			m.Extensions = map[string]json.RawMessage{workbenchKey: raw}
			change := WorkbenchChange{Object: object, Field: "imported_take", Action: "edit", Value: &first.ID}
			apply := func(human, verified bool, want error) string {
				t.Helper()
				id := newID()
				plan, err := prepareWorkbenchWrite(human, verified)(m, CommitRequest{CommitID: id, Changes: &Changes{Workbench: &[]WorkbenchChange{change}}})
				if err != want {
					t.Fatalf("got %v want %v", err, want)
				}
				if err == nil {
					m = plan.Manifest
				}
				return id
			}
			apply(true, false, ErrForbidden)
			for _, action := range []string{"draft", "suggest", "edit"} {
				change.Action = action
				apply(false, false, ErrForbidden)
			}
			change.Field = "original"
			apply(true, true, ErrForbidden)
			change.Field = "imported_take"
			change.Object = "main"
			apply(true, true, ErrForbidden)
			change.Object = object
			base := apply(true, true, nil)
			change.Value = &second.ID
			apply(true, true, ErrConflict)
			change.Base = base
			change.Base = apply(true, true, nil)
			verify := func(current, old File) {
				t.Helper()
				board, err := readWorkbench(m)
				clip := board[object]["imported_take"]
				if err != nil || len(board) != 1 || len(board[object]) != 2 || !clip.Human || clip.Value != current.ID ||
					clip.FileVersion != current.Content.VersionID || len(clip.OriginalHistory) != 1 ||
					clip.OriginalHistory[old.ID] != old.Content.VersionID || previewInputsFor(m, board[object]) != previewInputsFor(m, row) {
					t.Fatal("unexpected shot state", board, err)
				}
				if checkWorkbenchFiles(m, m, nil) != nil {
					t.Fatal("stable files rejected")
				}
				for _, file := range []File{current, old} {
					if checkWorkbenchFiles(m, m, map[string]bool{file.ID: true}) != ErrConflict {
						t.Fatal("pinned file lost")
					}
				}
			}
			verify(second, first)
			change.Value = &first.ID
			apply(true, true, nil)
			verify(first, second)
		})
	}
}
