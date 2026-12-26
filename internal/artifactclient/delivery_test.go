package artifactclient

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/verdantflarehub/verdantflare-app-project/internal/project"
)

func TestResolveDeliveryMedia(t *testing.T) {
	id := func() string { return uuid.Must(uuid.NewV7()).String() }
	p := project.Principal{SubjectID: id(), OrganizationID: id(), RequestID: id()}
	pid := id()
	v := project.ContentVersion{SchemaVersion: 2, ContentRef: project.ContentRef{StoreID: id(), ArtifactID: id(), VersionID: id()}, VersionNo: 1, CreatedAt: time.Now().UTC(), CreatedBy: p.SubjectID, OrganizationID: p.OrganizationID, Source: project.Source{Kind: "user_import", ProjectID: pid}, Size: 42, MIME: "image/png", SHA256: strings.Repeat("a", 64)}
	fixed := "vfa1_" + v.VersionID
	for _, mode := range []string{"valid", "project", "version", "request"} {
		t.Run(mode, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var args map[string]string
				if r.Method != "POST" || r.URL.Path != "/v2/artifacts/media/resolve" || r.Header.Get("X-Project-Id") != pid || r.Header.Get("X-User-Id") != p.SubjectID || r.Header.Get("X-Organization-Id") != p.OrganizationID || json.NewDecoder(r.Body).Decode(&args) != nil || len(args) != 2 || args["artifact_id"] != fixed || args["project_id"] != pid {
					t.Error("invalid scope")
				}
				result := v
				w.Header().Set("X-Request-Id", p.RequestID)
				switch mode {
				case "request":
					w.Header().Set("X-Request-Id", id())
				case "project":
					result.Source.ProjectID = id()
				case "version":
					result.VersionID = id()
				}
				json.NewEncoder(w).Encode(result)
			}))
			defer server.Close()
			client, err := New(server.URL, strings.Repeat("t", 32))
			if err != nil {
				t.Fatal(err)
			}
			out, err := client.ResolveDeliveryMedia(t.Context(), p, pid, fixed)
			if (mode == "valid") != (err == nil) || err == nil && out.ContentRef != v.ContentRef {
				t.Fatal(mode, err)
			}
		})
	}
}

func TestQuotePersonalAudioTransport(t *testing.T) {
	id := func() string { return uuid.Must(uuid.NewV7()).String() }
	p := project.Principal{SubjectID: id(), OrganizationID: id(), RequestID: id()}
	pid, fixed, sha := id(), "vfa1_"+id(), strings.Repeat("b", 64)
	for _, mode := range []string{"valid", "missing-mode", "wrong-id", "oversize", "invalid-type", "missing-points", "denied"} {
		t.Run(mode, func(t *testing.T) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				var in struct {
					Tool      string
					Arguments map[string]string
				}
				if r.Method != "POST" || r.URL.Path != "/v2/artifacts/media/budget" || r.Header.Get("X-Project-Id") != pid || r.Header.Get("X-User-Id") != p.SubjectID || r.Header.Get("X-Organization-Id") != p.OrganizationID || r.Header.Get("X-Request-Id") != p.RequestID || json.NewDecoder(r.Body).Decode(&in) != nil || in.Tool != "artifact.lookup" || len(in.Arguments) != 3 || in.Arguments["project_id"] != pid || in.Arguments["artifact_id"] != fixed || in.Arguments["personal_audio_sha256"] != sha {
					t.Error("invalid request")
				}
				w.Header().Set("X-Request-Id", p.RequestID)
				w.Header().Set("Content-Type", "application/json")
				basis := map[string]any{"operation": "lookup", "count": 1, "size_bytes": 2048, "mime": "audio/wav", "mode": "personal_audio"}
				q := map[string]any{"basis": basis, "tool": "artifact.lookup", "estimated_at": time.Now().UTC(), "status": "free", "items": []any{}, "points": nil, "reason": nil}
				switch mode {
				case "missing-mode":
					delete(basis, "mode")
				case "wrong-id":
					w.Header().Set("X-Request-Id", id())
				case "oversize":
					basis["size_bytes"] = 2<<20 + 1
				case "invalid-type":
					basis["mime"] = "image/png"
				case "missing-points":
					delete(q, "points")
				case "denied":
					w.WriteHeader(403)
					q = map[string]any{"code": "PERMISSION_DENIED", "message": "denied", "request_id": p.RequestID}
				}
				json.NewEncoder(w).Encode(q)
			}))
			defer server.Close()
			c, err := New(server.URL, strings.Repeat("t", 32))
			if err != nil {
				t.Fatal(err)
			}
			err = c.QuotePersonalAudio(t.Context(), p, pid, fixed, sha)
			if (mode == "valid") != (err == nil) || mode == "denied" && err != project.ErrForbidden || requests != 1 {
				t.Fatal(mode, requests, err)
			}
		})
	}
}
