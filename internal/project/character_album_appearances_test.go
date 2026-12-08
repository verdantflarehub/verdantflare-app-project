package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMusicCastTriggersSchemaWithoutProduction(t *testing.T) {
	m := Manifest{ProjectID: dramaID(1), Category: "music"}
	validCastDoc := func() contentObject {
		return contentObject{
			"schema_version": 1,
			"kind":           "project-content",
			"category":       "music",
			"music": contentObject{
				"mvs": []any{
					contentObject{
						"key":   "mv_main",
						"title": "主 MV",
						"cast": []any{
							contentObject{
								"key":  "haruko",
								"name": "晴子",
								"role": "lead",
								"character_source": contentObject{
									"project_id":         dramaID(201),
									"revision_id":        dramaID(202),
									"reference_file_ids": []any{dramaID(203)},
								},
							},
							contentObject{
								"key":              "guest_unbound",
								"name":             "未绑定路人",
								"role":             "cameo",
								"character_source": nil,
							},
						},
					},
				},
			},
		}
	}

	if err := ValidateDramaContent(dramaBytes(t, validCastDoc()), m); err != nil {
		t.Fatalf("valid music cast without production rejected: %v", err)
	}

	// Negative cases: all lack `production`, yet must enter schema / cast checks and be rejected.
	cases := map[string]func() contentObject{
		"invalid role": func() contentObject {
			doc := validCastDoc()
			mv := objectOf(listOf(objectOf(doc["music"])["mvs"])[0])
			objectOf(listOf(mv["cast"])[0])["role"] = "guest"
			return doc
		},
		"101 cast items": func() contentObject {
			doc := validCastDoc()
			cast := make([]any, 0, 101)
			for i := 0; i < 101; i++ {
				cast = append(cast, contentObject{
					"key":              fmt.Sprintf("actor_%03d", i),
					"name":             fmt.Sprintf("演员 %d", i),
					"role":             "cameo",
					"character_source": nil,
				})
			}
			objectOf(listOf(objectOf(doc["music"])["mvs"])[0])["cast"] = cast
			return doc
		},
		"duplicate cast key": func() contentObject {
			doc := validCastDoc()
			mv := objectOf(listOf(objectOf(doc["music"])["mvs"])[0])
			mv["cast"] = []any{
				contentObject{"key": "dup", "name": "晴子1", "role": "lead", "character_source": nil},
				contentObject{"key": "dup", "name": "晴子2", "role": "support", "character_source": nil},
			}
			return doc
		},
		"unknown field on castMember": func() contentObject {
			doc := validCastDoc()
			mv := objectOf(listOf(objectOf(doc["music"])["mvs"])[0])
			objectOf(listOf(mv["cast"])[0])["extra"] = "nope"
			return doc
		},
		"cast on songs forbidden": func() contentObject {
			return contentObject{
				"schema_version": 1,
				"kind":           "project-content",
				"category":       "music",
				"music": contentObject{
					"songs": []any{
						contentObject{
							"key":   "song_1",
							"title": "主题曲",
							"cast":  []any{},
						},
					},
				},
			}
		},
		"cast on voice models forbidden": func() contentObject {
			return contentObject{
				"schema_version": 1,
				"kind":           "project-content",
				"category":       "music",
				"music": contentObject{
					"voice": contentObject{
						"models": []any{
							contentObject{
								"key":   "voice_1",
								"title": "声模",
								"cast":  []any{},
							},
						},
					},
				},
			}
		},
	}

	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			if err := ValidateDramaContent(dramaBytes(t, build()), m); err == nil {
				t.Fatalf("case %q should have been rejected", name)
			}
		})
	}
}

func TestCharacterAlbum99LimitAndLegacyCompat(t *testing.T) {
	svc := &Service{}
	p := Principal{OrganizationID: dramaID(1), SubjectID: dramaID(2), RequestID: dramaID(3)}

	buildChar := func(extCount int, refCount int) (Manifest, contentObject) {
		m := Manifest{ProjectID: dramaID(10), Category: "character"}
		extIDs := make([]any, 0, extCount)
		for i := 0; i < extCount; i++ {
			fid := dramaID(1000 + i)
			m.Files = append(m.Files, File{
				ID:      fid,
				Path:    fmt.Sprintf("extensions/alb/%03d.png", i+1),
				Role:    "output",
				Content: ContentRef{StoreID: dramaID(90), ArtifactID: dramaID(2000 + i), VersionID: dramaID(3000 + i)},
			})
			extIDs = append(extIDs, fid)
		}
		refIDs := make([]any, 0, refCount)
		for i := 0; i < refCount; i++ {
			fid := dramaID(5000 + i)
			m.Files = append(m.Files, File{
				ID:      fid,
				Path:    fmt.Sprintf("references/ref_%03d.png", i+1),
				Role:    "reference",
				Content: ContentRef{StoreID: dramaID(90), ArtifactID: dramaID(6000 + i), VersionID: dramaID(7000 + i)},
			})
			refIDs = append(refIDs, fid)
		}
		charObj := contentObject{
			"name": "晴子 v2",
		}
		if extCount > 0 || refCount > 0 {
			extObj := contentObject{
				"key":             "daily_album",
				"title":           "001 · 晴子日常写真集",
				"result_file_ids": extIDs,
			}
			if extCount > 0 {
				extObj["image_file_id"] = extIDs[0]
			}
			if refCount > 0 {
				extObj["reference_file_ids"] = refIDs
			}
			charObj["extensions"] = []any{extObj}
		}
		root := contentObject{
			"schema_version": 1,
			"kind":           "project-content",
			"category":       "character",
			"character":      charObj,
		}
		return m, root
	}

	// 99 result images: allowed on initial revision.
	m99, root99 := buildChar(99, 0)
	if err := svc.checkCharacterRevision(context.Background(), p, m99, "", dramaBytes(t, root99), preparePlan{}); err != nil {
		t.Fatalf("99-image album rejected: %v", err)
	}

	// 100 result images: rejected with explicit 99 limit message and extensions path.
	m100, root100 := buildChar(100, 0)
	err := svc.checkCharacterRevision(context.Background(), p, m100, "", dramaBytes(t, root100), preparePlan{})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("100-image album expected ErrInvalid, got %v", err)
	}
	var contentErr *contentValidationError
	if !errors.As(err, &contentErr) || !strings.Contains(contentErr.Path, "extensions") || !strings.Contains(contentErr.Reason, "99") {
		t.Fatalf("100-image album error missing path/99 reason: %+v", err)
	}

	// Legacy over-limit (105 images): unchanged result_file_ids passes when editing title/overview.
	_, prior105 := buildChar(105, 0)
	_, next105Same := buildChar(105, 0)
	objectOf(listOf(objectOf(next105Same["character"])["extensions"])[0])["title"] = "修改标题但未改图片"
	if err := checkCharacterExtensionLimits(objectOf(prior105["character"]), objectOf(next105Same["character"])); err != nil {
		t.Fatalf("legacy over-limit unchanged result_file_ids should pass: %v", err)
	}

	// Legacy over-limit (105 -> 104): changed result_file_ids still > 99 -> rejected.
	_, next104 := buildChar(104, 0)
	if err := checkCharacterExtensionLimits(objectOf(prior105["character"]), objectOf(next104["character"])); !errors.Is(err, ErrInvalid) {
		t.Fatalf("legacy over-limit changed to 104 should be rejected, got %v", err)
	}

	// Legacy over-limit trimmed to 99 -> allowed.
	if err := checkCharacterExtensionLimits(objectOf(prior105["character"]), objectOf(root99["character"])); err != nil {
		t.Fatalf("legacy over-limit trimmed to 99 should pass: %v", err)
	}

	// General reference_file_ids > 99 (e.g. 105) remain allowed (general 1000 cap unchanged).
	mRef105, rootRef105 := buildChar(1, 105)
	if err := svc.checkCharacterRevision(context.Background(), p, mRef105, "", dramaBytes(t, rootRef105), preparePlan{}); err != nil {
		t.Fatalf("general reference_file_ids with 105 images should remain allowed: %v", err)
	}
}

func TestCharacterCardsHTTPValidationAndCursorStaleEnvelope(t *testing.T) {
	token := strings.Repeat("t", 32)
	h, err := (&Service{}).HTTPHandler(token)
	if err != nil {
		t.Fatal(err)
	}
	charA := dramaID(10)
	charB := dramaID(11)
	albumCurA := encodeCursor(albumCursor{V: 1, ProjectID: charA, CardKind: "album", RevisionID: dramaID(20), Offset: 1})
	appCurA := encodeCursor(appearanceCursor{
		V:            1,
		ProjectID:    charA,
		CardKind:     "appearance",
		SnapshotAt:   time.Now().UTC().Format(time.RFC3339Nano),
		Scanned:      1,
		PrefixDigest: strings.Repeat("a", 64),
	})

	cases := []struct {
		name string
		body string
	}{
		{"missing card_kind", fmt.Sprintf(`{"project_id":%q}`, charA)},
		{"invalid card_kind", fmt.Sprintf(`{"project_id":%q,"card_kind":"other"}`, charA)},
		{"limit 51", fmt.Sprintf(`{"project_id":%q,"card_kind":"album","limit":51}`, charA)},
		{"limit -1", fmt.Sprintf(`{"project_id":%q,"card_kind":"album","limit":-1}`, charA)},
		{"invalid project_id", `{"project_id":"bad","card_kind":"album"}`},
		{"tampered cursor", fmt.Sprintf(`{"project_id":%q,"card_kind":"appearance","cursor":"tampered!"}`, charA)},
		{"cross-character album cursor", fmt.Sprintf(`{"project_id":%q,"card_kind":"album","cursor":%q}`, charB, albumCurA)},
		{"cross-character appearance cursor", fmt.Sprintf(`{"project_id":%q,"card_kind":"appearance","cursor":%q}`, charB, appCurA)},
		{"cross-kind album->appearance cursor", fmt.Sprintf(`{"project_id":%q,"card_kind":"appearance","cursor":%q}`, charA, albumCurA)},
		{"cross-kind appearance->album cursor", fmt.Sprintf(`{"project_id":%q,"card_kind":"album","cursor":%q}`, charA, appCurA)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/internal/v1/project/character_cards", strings.NewReader(tc.body))
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("X-Organization-Id", dramaID(1))
			req.Header.Set("X-User-Id", dramaID(2))
			req.Header.Set("X-Request-Id", dramaID(3))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			var env struct {
				Code string `json:"code"`
			}
			if w.Code != http.StatusBadRequest || json.Unmarshal(w.Body.Bytes(), &env) != nil || env.Code != "INVALID_ARGUMENT" {
				t.Fatalf("%s: status=%d body=%s", tc.name, w.Code, w.Body.String())
			}
		})
	}

	// Verify CursorStaleError HTTP envelope carries INVALID_ARGUMENT + cursor_stale reason.
	w := httptest.NewRecorder()
	httpError(w, Principal{RequestID: dramaID(3)}, &CursorStaleError{})
	var staleEnv struct {
		Code    string            `json:"code"`
		Details map[string]string `json:"details"`
	}
	if w.Code != http.StatusBadRequest || json.Unmarshal(w.Body.Bytes(), &staleEnv) != nil ||
		staleEnv.Code != "INVALID_ARGUMENT" || staleEnv.Details["reason"] != "cursor_stale" || staleEnv.Details["reason_code"] != "cursor_stale" {
		t.Fatalf("unexpected cursor_stale envelope: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestCharacterCardsAlbumExtractionAndPagination(t *testing.T) {
	charID := dramaID(10)
	revID := dramaID(20)
	f1 := dramaID(101)
	f2 := dramaID(102)
	foreignFile := dramaID(999)
	manifest := Manifest{
		ProjectID: charID,
		Category:  "character",
		Files: []File{
			{ID: f1, Path: "extensions/a1/cover.png"},
			{ID: f2, Path: "extensions/a2/cover.png"},
		},
	}
	root := contentObject{
		"character": contentObject{
			"extensions": []any{
				contentObject{"key": "alb_1", "title": "第一本写真", "image_file_id": f1, "result_file_ids": []any{f1, f2}},
				contentObject{"key": "alb_2", "title": "第二本写真", "image_file_id": foreignFile, "result_file_ids": []any{f2}},
				contentObject{"key": "alb_3", "title": "第三本写真", "result_file_ids": []any{}},
			},
		},
	}

	var gotKeys []string
	offset := 0
	for pageNum := 1; pageNum <= 5; pageNum++ {
		res, err := extractAlbumCards(charID, revID, "2026-12-08T00:00:00Z", manifest, root, pageNum == 1, offset, 1)
		if err != nil {
			t.Fatalf("page %d failed: %v", pageNum, err)
		}
		if res.Total == nil || *res.Total != 3 {
			t.Fatalf("page %d total=%v, want 3", pageNum, res.Total)
		}
		if len(res.Cards) != 1 {
			t.Fatalf("page %d len(cards)=%d, want 1", pageNum, len(res.Cards))
		}
		c := res.Cards[0]
		gotKeys = append(gotKeys, c.Source.UnitKey)
		if c.CardKind != "album" || c.Action != "open_local" || c.Source.UnitKind != "character_extension" {
			t.Fatalf("unexpected album card metadata: %+v", c)
		}
		if pageNum == 1 && (c.Cover == nil || c.Cover.FileID != f1 || c.Cover.RevisionID != revID || !c.Editable || c.Count == nil || *c.Count != 2) {
			t.Fatalf("unexpected page 1 card: %+v", c)
		}
		if pageNum == 2 && (c.Cover != nil || c.Editable) {
			t.Fatalf("page 2 foreign cover should be nil and reader editable=false: %+v", c)
		}
		if res.NextCursor == "" {
			break
		}
		cur, err := decodeAlbumCursor(res.NextCursor, charID)
		if err != nil {
			t.Fatalf("decode album cursor: %v", err)
		}
		offset = cur.Offset
	}
	if strings.Join(gotKeys, ",") != "alb_1,alb_2,alb_3" {
		t.Fatalf("album order mismatch: got %v", gotKeys)
	}
}

func TestCharacterCardsAppearanceExtractorsAndCoverRules(t *testing.T) {
	charID := dramaID(10)
	charRev1 := dramaID(11)
	charRev2 := dramaID(12)
	charRevs := map[string]bool{charRev1: true, charRev2: true}

	t.Run("drama cover priority and strict manifest membership", func(t *testing.T) {
		dramaProj := dramaID(100)
		dramaRev := dramaID(101)
		srcRefFile := dramaID(900) // belongs to character, NOT drama manifest
		nonImgFile := dramaID(102)
		verImgFile := dramaID(103)
		fileIDsImg := dramaID(104)
		refIDsImg := dramaID(105)
		manifest := Manifest{
			ProjectID: dramaProj,
			Name:      "雨夜渡符",
			Category:  "ai_short_drama",
			Files: []File{
				{ID: nonImgFile, Path: "notes/char.md"},
				{ID: verImgFile, Path: "globals/haruko/v1.png"},
				{ID: fileIDsImg, Path: "globals/haruko/out.jpg"},
				{ID: refIDsImg, Path: "globals/haruko/ref.webp"},
			},
		}
		// 1. versions[].file_refs wins over file_ids & reference_file_ids, skipping non-image .md.
		root := contentObject{
			"ai_short_drama": contentObject{
				"globals": []any{
					contentObject{
						"key":  "haruko_first",
						"kind": "character",
						"name": "晴子",
						"character_source": contentObject{
							"project_id":         charID,
							"revision_id":        charRev1,
							"reference_file_ids": []any{srcRefFile},
						},
						"versions": []any{
							contentObject{"key": "v1", "file_refs": []any{
								contentObject{"file_id": nonImgFile},
								contentObject{"file_id": verImgFile},
							}},
						},
						"file_ids":           []any{fileIDsImg},
						"reference_file_ids": []any{refIDsImg},
					},
					contentObject{
						"key":  "haruko_second",
						"kind": "character",
						"name": "晴子分身",
						"character_source": contentObject{
							"project_id":         charID,
							"revision_id":        charRev2,
							"reference_file_ids": []any{srcRefFile},
						},
						"file_ids": []any{fileIDsImg},
					},
				},
			},
		}
		cards := extractDramaAppearanceCards(dramaProj, dramaRev, "雨夜渡符", "2026-12-08T00:00:00Z", manifest, root, charID, charRev2)
		if len(cards) != 1 {
			t.Fatalf("drama should emit 1 card, got %d", len(cards))
		}
		c := cards[0]
		if c.Source.UnitKind != "drama_character" || c.Source.UnitKey != "haruko_first" || c.RoleLabel != "" || c.Badge != "短剧" || c.Editable {
			t.Fatalf("unexpected drama card: %+v", c)
		}
		if c.PinnedRevision == nil || c.PinnedRevision.RevisionID != charRev1 || c.PinnedRevision.Latest {
			t.Fatalf("expected outdated pinned_revision=%s latest=false, got %+v", charRev1, c.PinnedRevision)
		}
		if c.Cover == nil || c.Cover.ProjectID != dramaProj || c.Cover.RevisionID != dramaRev || c.Cover.FileID != verImgFile {
			t.Fatalf("expected version image cover %s, got %+v", verImgFile, c.Cover)
		}

		// 2. First matching global has no manifest image (only source reference_file_ids): cover MUST be nil even though second global has an image!
		first := objectOf(listOf(objectOf(root["ai_short_drama"])["globals"])[0])
		first["versions"] = []any{}
		first["file_ids"] = []any{nonImgFile}
		first["reference_file_ids"] = []any{srcRefFile}
		cardsNoImg := extractDramaAppearanceCards(dramaProj, dramaRev, "雨夜渡符", "2026-12-08T00:00:00Z", manifest, root, charID, charRev2)
		if len(cardsNoImg) != 1 || cardsNoImg[0].Cover != nil {
			t.Fatalf("drama without own manifest image must return nil cover (never use character_source.reference_file_ids or second global), got %+v", cardsNoImg)
		}
	})

	t.Run("video multi-cast first match, foreign portrait nil cover, invalid revision filtered", func(t *testing.T) {
		videoProj := dramaID(200)
		videoRev := dramaID(201)
		localPortrait := dramaID(202)
		foreignPortrait := dramaID(998)
		manifest := Manifest{
			ProjectID: videoProj,
			Name:      "雨夜短片",
			Category:  "video",
			Files:     []File{{ID: localPortrait, Path: "cast/lead.png"}},
		}
		// Multiple cast entries referencing same character: first valid hit wins.
		root := contentObject{
			"video": contentObject{
				"cast": []any{
					contentObject{"key": "lead_a", "name": "晴子主角", "role": "lead", "project_id": charID, "revision_id": charRev2, "portrait_file_id": localPortrait},
					contentObject{"key": "support_b", "name": "晴子替身", "role": "support", "project_id": charID, "revision_id": charRev1, "portrait_file_id": localPortrait},
				},
			},
		}
		cards := extractVideoAppearanceCards(videoProj, videoRev, "雨夜短片", "2026-12-08T00:00:00Z", manifest, root, charID, charRev2, charRevs)
		if len(cards) != 1 || cards[0].Source.UnitKey != "lead_a" || cards[0].Source.UnitKind != "video_cast" || cards[0].RoleLabel != "主演" || cards[0].Cover == nil || cards[0].Cover.FileID != localPortrait || !cards[0].PinnedRevision.Latest {
			t.Fatalf("unexpected video first-match card: %+v", cards)
		}

		// Foreign portrait_file_id not in video manifest -> cover MUST be nil.
		objectOf(listOf(objectOf(root["video"])["cast"])[0])["portrait_file_id"] = foreignPortrait
		cardsForeign := extractVideoAppearanceCards(videoProj, videoRev, "雨夜短片", "2026-12-08T00:00:00Z", manifest, root, charID, charRev2, charRevs)
		if len(cardsForeign) != 1 || cardsForeign[0].Cover != nil {
			t.Fatalf("video with foreign portrait_file_id must have nil cover, got %+v", cardsForeign)
		}

		// Invalid cast[].revision_id (not belonging to character project) -> NO card emitted.
		rootBadRev := contentObject{
			"video": contentObject{
				"cast": []any{
					contentObject{"key": "bad_ref", "name": "伪造引用", "role": "lead", "project_id": charID, "revision_id": dramaID(777), "portrait_file_id": localPortrait},
				},
			},
		}
		if got := extractVideoAppearanceCards(videoProj, videoRev, "雨夜短片", "2026-12-08T00:00:00Z", manifest, rootBadRev, charID, charRev2, charRevs); len(got) != 0 {
			t.Fatalf("video with non-character revision_id must emit 0 cards, got %+v", got)
		}
	})

	t.Run("music MV emits one card per matching unit", func(t *testing.T) {
		musicProj := dramaID(300)
		musicRev := dramaID(301)
		mvCover := dramaID(302)
		manifest := Manifest{
			ProjectID: musicProj,
			Name:      "直到世界尽头",
			Category:  "music",
			Files:     []File{{ID: mvCover, Path: "mv/cover.png"}},
		}
		root := contentObject{
			"music": contentObject{
				"mvs": []any{
					contentObject{
						"key":           "mv_1",
						"title":         "第一版 MV",
						"image_file_id": mvCover,
						"cast": []any{
							contentObject{"key": "haruko", "name": "晴子", "role": "lead", "character_source": contentObject{"project_id": charID, "revision_id": charRev2, "reference_file_ids": []any{dramaID(500)}}},
						},
					},
					contentObject{
						"key":   "mv_other",
						"title": "无人参演 MV",
						"cast":  []any{contentObject{"key": "anon", "name": "路人", "role": "cameo", "character_source": nil}},
					},
					contentObject{
						"key":           "mv_2",
						"title":         "番外 MV",
						"image_file_id": dramaID(999), // not in manifest -> nil cover
						"cast": []any{
							contentObject{"key": "haruko_cameo", "name": "晴子", "role": "cameo", "character_source": contentObject{"project_id": charID, "revision_id": charRev1, "reference_file_ids": []any{dramaID(500)}}},
						},
					},
				},
			},
		}
		cards := extractMusicAppearanceCards(musicProj, musicRev, "直到世界尽头", "2026-12-08T00:00:00Z", manifest, root, charID, charRev2)
		if len(cards) != 2 {
			t.Fatalf("music with 2 matching MVs should emit 2 cards, got %d", len(cards))
		}
		if cards[0].Source.UnitKind != "music_mv" || cards[0].Source.UnitKey != "mv_1" || cards[0].RoleLabel != "主演" || cards[0].Cover == nil || !cards[0].PinnedRevision.Latest {
			t.Fatalf("unexpected mv_1 card: %+v", cards[0])
		}
		if cards[1].Source.UnitKey != "mv_2" || cards[1].RoleLabel != "客串" || cards[1].Cover != nil || cards[1].PinnedRevision.Latest {
			t.Fatalf("unexpected mv_2 card: %+v", cards[1])
		}
	})
}

func TestCharacterCardsAppearanceScanStateMachine(t *testing.T) {
	charID := dramaID(10)
	t0Str := "2026-12-08T00:00:00.123456Z"

	t.Run("401 zero-hit candidates terminate on page 3 with <=200 reads per page", func(t *testing.T) {
		cands := make([]appearanceCandidate, 401)
		for i := range cands {
			cands[i] = appearanceCandidate{ProjectID: dramaID(1000 + i), RevisionID: dramaID(2000 + i), Category: "music"}
		}
		var cur *appearanceCursor
		var scannedSeq []int
		var readCounts []int
		pages := 0
		for {
			pages++
			res, reads, err := scanAppearancePage(charID, t0Str, 24, maxAppearanceContentReads, cands, cur, func(appearanceCandidate) ([]CharacterCard, error) {
				return nil, nil
			})
			if err != nil {
				t.Fatalf("page %d failed: %v", pages, err)
			}
			if reads > maxAppearanceContentReads {
				t.Fatalf("page %d read %d > 200", pages, reads)
			}
			readCounts = append(readCounts, reads)
			if res.NextCursor == "" {
				break
			}
			nextCur, _, err := decodeAppearanceCursor(res.NextCursor, charID)
			if err != nil {
				t.Fatalf("decode next cursor: %v", err)
			}
			scannedSeq = append(scannedSeq, nextCur.Scanned)
			cur = nextCur
			if pages > 10 {
				t.Fatal("pagination did not terminate")
			}
		}
		if pages != 3 || readCounts[0] != 200 || readCounts[1] != 200 || readCounts[2] != 1 {
			t.Fatalf("expected 3 pages with reads [200 200 1], got pages=%d reads=%v", pages, readCounts)
		}
		if len(scannedSeq) != 2 || scannedSeq[0] != 200 || scannedSeq[1] != 400 {
			t.Fatalf("expected strictly increasing n [200 400], got %v", scannedSeq)
		}
	})

	t.Run("3-unit MV limit=1 continuation and boundary change triggers cursor_stale", func(t *testing.T) {
		mvCand := appearanceCandidate{ProjectID: dramaID(500), RevisionID: dramaID(501), Category: "music"}
		cands := []appearanceCandidate{mvCand}
		units := []CharacterCard{
			{CardKind: "appearance", Title: "P · MV1", Source: CardSource{ProjectID: mvCand.ProjectID, UnitKind: "music_mv", UnitKey: "mv_1"}},
			{CardKind: "appearance", Title: "P · MV2", Source: CardSource{ProjectID: mvCand.ProjectID, UnitKind: "music_mv", UnitKey: "mv_2"}},
			{CardKind: "appearance", Title: "P · MV3", Source: CardSource{ProjectID: mvCand.ProjectID, UnitKind: "music_mv", UnitKey: "mv_3"}},
		}
		var cur *appearanceCursor
		var page1Cur *appearanceCursor
		var got []string
		for i := 0; i < 5; i++ {
			res, _, err := scanAppearancePage(charID, t0Str, 1, maxAppearanceContentReads, cands, cur, func(appearanceCandidate) ([]CharacterCard, error) {
				return units, nil
			})
			if err != nil {
				t.Fatalf("step %d failed: %v", i, err)
			}
			for _, c := range res.Cards {
				got = append(got, c.Source.UnitKey)
			}
			if res.NextCursor == "" {
				break
			}
			nextCur, _, err := decodeAppearanceCursor(res.NextCursor, charID)
			if err != nil {
				t.Fatal(err)
			}
			if i == 0 {
				page1Cur = nextCur
			}
			cur = nextCur
		}
		if strings.Join(got, ",") != "mv_1,mv_2,mv_3" {
			t.Fatalf("expected mv_1,mv_2,mv_3, got %v", got)
		}

		// Boundary changes (revocation/delete, revision change) must return CursorStaleError.
		for name, mutated := range map[string][]appearanceCandidate{
			"boundary deleted/revoked": {},
			"boundary revision changed": {{ProjectID: mvCand.ProjectID, RevisionID: dramaID(502), Category: "music"}},
			"new item moved before boundary": {
				{ProjectID: dramaID(600), RevisionID: dramaID(601), Category: "music"},
				mvCand,
			},
		} {
			_, _, err := scanAppearancePage(charID, t0Str, 1, maxAppearanceContentReads, mutated, page1Cur, func(appearanceCandidate) ([]CharacterCard, error) {
				return units, nil
			})
			var stale *CursorStaleError
			if !errors.As(err, &stale) {
				t.Fatalf("%s: expected CursorStaleError, got %v", name, err)
			}
		}
	})

	t.Run("over 5000 candidates are not truncated", func(t *testing.T) {
		cands := make([]appearanceCandidate, 5001)
		for i := range cands {
			cands[i] = appearanceCandidate{ProjectID: dramaID(10000 + i), RevisionID: dramaID(20000 + i), Category: "music"}
		}
		// Jump directly near the tail by simulating a valid cursor at n=5000.
		tailCur := &appearanceCursor{
			V:            1,
			ProjectID:    charID,
			CardKind:     "appearance",
			SnapshotAt:   t0Str,
			Scanned:      5000,
			PrefixDigest: appearancePrefixDigest(cands, 5000),
		}
		res, reads, err := scanAppearancePage(charID, t0Str, 24, maxAppearanceContentReads, cands, tailCur, func(c appearanceCandidate) ([]CharacterCard, error) {
			return []CharacterCard{{CardKind: "appearance", Title: "Tail", Source: CardSource{ProjectID: c.ProjectID, UnitKind: "music_mv", UnitKey: "mv_tail"}}}, nil
		})
		if err != nil || reads != 1 || len(res.Cards) != 1 || res.Cards[0].Source.ProjectID != cands[5000].ProjectID || res.NextCursor != "" {
			t.Fatalf("5001st candidate should not be truncated: reads=%d res=%+v err=%v", reads, res, err)
		}
	})
}

func TestCharacterCardsSkipsInvalidUnitKeys(t *testing.T) {
	charID := dramaID(10)
	charRev := dramaID(11)
	charRevs := map[string]bool{charRev: true}
	longKey129 := strings.Repeat("a", 129)
	maxKey128 := strings.Repeat("b", 128)
	invalidKeys := []string{"", "lead actor", "bad/key", "晴子", longKey129}

	t.Run("video cast skips invalid keys and accepts compliant keys", func(t *testing.T) {
		videoProj := dramaID(210)
		videoRev := dramaID(211)
		m := Manifest{ProjectID: videoProj, Name: "视频", Category: "video"}
		for _, bad := range invalidKeys {
			root := contentObject{
				"video": contentObject{
					"cast": []any{
						contentObject{"key": bad, "name": "晴子", "role": "lead", "project_id": charID, "revision_id": charRev},
					},
				},
			}
			if got := extractVideoAppearanceCards(videoProj, videoRev, "视频", "2026-12-08T00:00:00Z", m, root, charID, charRev, charRevs); len(got) != 0 {
				t.Fatalf("video invalid key %q should emit 0 cards, got %+v", bad, got)
			}
		}
		// Invalid first hit followed by valid second hit emits only the compliant key.
		rootMixed := contentObject{
			"video": contentObject{
				"cast": []any{
					contentObject{"key": "lead actor", "name": "旧不合规", "role": "lead", "project_id": charID, "revision_id": charRev},
					contentObject{"key": maxKey128, "name": "合规演员", "role": "support", "project_id": charID, "revision_id": charRev},
				},
			},
		}
		got := extractVideoAppearanceCards(videoProj, videoRev, "视频", "2026-12-08T00:00:00Z", m, rootMixed, charID, charRev, charRevs)
		if len(got) != 1 || got[0].Source.UnitKey != maxKey128 || got[0].RoleLabel != "配角" {
			t.Fatalf("video mixed keys expected valid 128-char key, got %+v", got)
		}
	})

	t.Run("drama skips invalid global key", func(t *testing.T) {
		dramaProj := dramaID(220)
		dramaRev := dramaID(221)
		m := Manifest{ProjectID: dramaProj, Name: "短剧", Category: "ai_short_drama"}
		for _, bad := range invalidKeys {
			root := contentObject{
				"ai_short_drama": contentObject{
					"globals": []any{
						contentObject{
							"key": bad, "kind": "character", "name": "晴子",
							"character_source": contentObject{"project_id": charID, "revision_id": charRev, "reference_file_ids": []any{dramaID(12)}},
						},
					},
				},
			}
			if got := extractDramaAppearanceCards(dramaProj, dramaRev, "短剧", "2026-12-08T00:00:00Z", m, root, charID, charRev); len(got) != 0 {
				t.Fatalf("drama invalid key %q should emit 0 cards, got %+v", bad, got)
			}
		}
	})

	t.Run("music MV skips invalid unit keys while keeping valid units", func(t *testing.T) {
		musicProj := dramaID(230)
		musicRev := dramaID(231)
		m := Manifest{ProjectID: musicProj, Name: "MV", Category: "music"}
		src := contentObject{"project_id": charID, "revision_id": charRev, "reference_file_ids": []any{dramaID(12)}}
		root := contentObject{
			"music": contentObject{
				"mvs": []any{
					contentObject{"key": "mv bad", "title": "非法1", "cast": []any{contentObject{"key": "a", "name": "晴子", "role": "lead", "character_source": src}}},
					contentObject{"key": longKey129, "title": "非法2", "cast": []any{contentObject{"key": "a", "name": "晴子", "role": "lead", "character_source": src}}},
					contentObject{"key": "mv_valid-1", "title": "合法", "cast": []any{contentObject{"key": "a", "name": "晴子", "role": "cameo", "character_source": src}}},
				},
			},
		}
		got := extractMusicAppearanceCards(musicProj, musicRev, "MV", "2026-12-08T00:00:00Z", m, root, charID, charRev)
		if len(got) != 1 || got[0].Source.UnitKey != "mv_valid-1" {
			t.Fatalf("music MV expected only mv_valid-1, got %+v", got)
		}
	})

	t.Run("album skips invalid extension key while keeping valid album", func(t *testing.T) {
		m := Manifest{ProjectID: charID, Category: "character"}
		root := contentObject{
			"character": contentObject{
				"extensions": []any{
					contentObject{"key": "bad key", "title": "非法", "result_file_ids": []any{}},
					contentObject{"key": "alb_ok-1", "title": "合法", "result_file_ids": []any{}},
				},
			},
		}
		res, err := extractAlbumCards(charID, charRev, "2026-12-08T00:00:00Z", m, root, true, 0, 10)
		if err != nil || len(res.Cards) != 1 || res.Cards[0].Source.UnitKey != "alb_ok-1" {
			t.Fatalf("album expected only alb_ok-1, got res=%+v err=%v", res, err)
		}
	})
}
