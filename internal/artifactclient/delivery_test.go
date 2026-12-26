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
