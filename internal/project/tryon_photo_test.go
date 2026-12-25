//go:build integration

package project

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPrivateTryOnPhoto(t *testing.T) {
	svc, _ := setupAlbumIntegration(t)
	ctx := t.Context()
	p := Principal{OrganizationID: newID(), SubjectID: newID(), RequestID: newID(), ReviewOrigin: "human_interactive"}
	result, err := svc.Create(ctx, p, CreateRequest{CommitID: newID(), Name: "Photo", Category: "character", EntryPath: "review.md", EntryText: "Private"})
	if err != nil {
		t.Fatal(err)
	}
	primary, token := newID(), newID()
	hash := sha256.Sum256([]byte(token))
	caller, err := ParseTryOnCallerFromEnv(func(k string) string {
		if k == "PROJECT_TRYON_TOKEN_SHA256" {
			return hex.EncodeToString(hash[:])
		}
		return ""
	}, primary, time.Now())
	if err != nil || caller == nil {
		t.Fatal(err)
	}
	handler, err := svc.HTTPHandlerWithCallers(primary, []ScopedCaller{*caller})
	if err != nil {
		t.Fatal(err)
	}
	check := func(path, user string, code int) {
		t.Helper()
		req := httptest.NewRequest("POST", path, strings.NewReader(`{"project_id":"`+result.ProjectID+`"}`))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-User-Id", user)
		req.Header.Set("X-Organization-Id", p.OrganizationID)
		req.Header.Set("X-Request-Id", newID())
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != code || code == 200 && strings.TrimSpace(w.Body.String()) != `{"allowed":true}` {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	other := newID()
	check(tryonPhotoPath, p.SubjectID, 200)
	check(tryonPhotoPath, other, 403)
	check("/internal/v1/project/open", p.SubjectID, 403)
	check("/internal/v1/project/commit", p.SubjectID, 403)
	for _, role := range []string{"reader", "editor", "none"} {
		if _, err = svc.ChangeMember(ctx, p, MemberChangeRequest{ProjectID: result.ProjectID, SubjectID: other, ChangeID: newID(), Role: role}); err != nil {
			t.Fatal(err)
		}
		check(tryonPhotoPath, other, 403)
		if role == "none" {
			check(tryonPhotoPath, p.SubjectID, 200)
		} else {
			check(tryonPhotoPath, p.SubjectID, 403)
		}
	}
}
