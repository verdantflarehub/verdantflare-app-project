package dashboard

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	html := []byte("<!doctype html><title>Project</title>")
	index, _ := json.Marshal(map[string]any{"schemaVersion": 1, "files": map[string]string{"index.html": hash(html)}})
	declaration, _ := json.Marshal(map[string]any{"schemaVersion": 1, "appId": "project", "appVersion": "0.1.0", "dashboard": map[string]any{"entryRef": "dashboard/index.html", "artifactDigest": "sha256:" + hash(index), "adapter": "wujie", "sdkMajor": 1, "minimumSdkVersion": "1.1.0", "requiredCapabilities": []string{"app.request", "navigation.request"}, "optionalCapabilities": []string{"artifact.read"}, "appApiPolicyRef": "project-dashboard-v1", "keepAlive": true}})
	navigation, _ := json.Marshal(map[string]any{"schemaVersion": 1, "appId": "project", "appVersion": "0.1.0", "artifactDigest": "sha256:" + hash(index), "entry": map[string]any{"entryId": "main", "title": "项目", "iconRef": "folder", "route": "/", "accessRuleRef": "project-read"}})
	for name, data := range map[string][]byte{"index.html": html, "asset-index.json": index, "dashboard-declaration.json": declaration, "navigation-declaration.json": navigation} {
		if err := os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}
func TestPackageBindsReleaseAndServesOriginalBytesBehindTrustedIdentity(t *testing.T) {
	root := fixture(t)
	a, err := Load(root, "0.1.0")
	if err != nil {
		t.Fatal(err)
	}
	h, err := a.Handler(strings.Repeat("s", 32))
	if err != nil {
		t.Fatal(err)
	}
	for _, authenticated := range []bool{false, true} {
		req := httptest.NewRequest("GET", "/internal/dashboard/navigation", nil)
		if authenticated {
			req.Header.Set("Authorization", "Bearer "+strings.Repeat("s", 32))
			for _, header := range []string{"X-User-Id", "X-Organization-Id", "X-Request-Id"} {
				req.Header.Set(header, "01900000-0000-7000-8000-000000000001")
			}
		}
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		if !authenticated && res.Code != 403 {
			t.Fatal("public package access")
		}
		if authenticated && (res.Code != 200 || !bytes.Equal(res.Body.Bytes(), a.Navigation())) {
			t.Fatal("navigation bytes were changed")
		}
	}
	if _, _, ok := a.File("navigation-declaration.json"); ok {
		t.Fatal("navigation in frontend index")
	}
	if _, _, ok := a.File("../index.html"); ok {
		t.Fatal("path escaped")
	}
	if _, err = Load(root, "0.2.0"); err == nil {
		t.Fatal("wrong release accepted")
	}
}
func TestPackageRejectsAssetAndNavigationTampering(t *testing.T) {
	for _, name := range []string{"index.html", "navigation-declaration.json"} {
		root := fixture(t)
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, []byte("tampered"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(root, "0.1.0"); err == nil {
			t.Fatalf("tampered %s accepted", name)
		}
	}
}

func TestPackageAcceptsReviewPolicyAndRejectsUnrecognizedPolicies(t *testing.T) {
	for _, test := range []struct {
		policy string
		valid  bool
	}{
		{"project-dashboard-v1", true},
		{"project-set-review-v1", true},
		{"project-character-bridge-v1", true},
		{"project-character-cards-v1", true},
		{"project-production-v1", true},
		{"world-set-review-v1", false},
		{"world-character-cards-v1", false},
		{"project-set-review-v2", false},
		{"project-set-review-v1-extra", false},
		{"project-character-cards-v2", false},
		{"project-character-cards-v1-extra", false},
		{"", false},
	} {
		t.Run(test.policy, func(t *testing.T) {
			root := fixture(t)
			filename := filepath.Join(root, "dashboard-declaration.json")
			raw, err := os.ReadFile(filename)
			if err != nil {
				t.Fatal(err)
			}
			var metadata map[string]any
			if err := json.Unmarshal(raw, &metadata); err != nil {
				t.Fatal(err)
			}
			metadata["dashboard"].(map[string]any)["appApiPolicyRef"] = test.policy
			raw, err = json.Marshal(metadata)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filename, raw, 0600); err != nil {
				t.Fatal(err)
			}
			assets, err := Load(root, "0.1.0")
			if test.valid != (err == nil) {
				t.Fatalf("policy acceptance=%v, want %v", err == nil, test.valid)
			}
			if test.valid && !bytes.Equal(assets.Declaration(), raw) {
				t.Fatal("accepted declaration bytes changed")
			}
		})
	}
}

func TestPackageAcceptsCurrentNavigationTitleAndRejectsUnknownTitle(t *testing.T) {
	for _, title := range []string{"项目管理", "其他应用"} {
		root := fixture(t)
		path := filepath.Join(root, "navigation-declaration.json")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var nav map[string]any
		if err = json.Unmarshal(raw, &nav); err != nil {
			t.Fatal(err)
		}
		nav["entry"].(map[string]any)["title"] = title
		raw, _ = json.Marshal(nav)
		if err = os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		_, err = Load(root, "0.1.0")
		if (title == "项目管理") != (err == nil) {
			t.Fatal(title, err)
		}
	}
}

func TestPackageAcceptsFourBusinessNavigationAndRejectsTamperedChildren(t *testing.T) {
	root := fixture(t)
	path := filepath.Join(root, "navigation-declaration.json")
	raw, _ := os.ReadFile(path)
	var nav map[string]any
	if err := json.Unmarshal(raw, &nav); err != nil {
		t.Fatal(err)
	}
	nav["schemaVersion"] = 2
	entry := nav["entry"].(map[string]any)
	entry["title"], entry["route"] = "项目管理", ""
	children := []navigationChild{
		{"character", "角色设计", "/projects?category=character", "project-read", 0},
		{"music", "音乐制作", "/projects?category=music", "project-read", 1},
		{"video", "创意视频", "/projects?category=video", "project-read", 2},
		{"ai_short_drama", "短剧制作", "/projects?category=ai_short_drama", "project-read", 3},
	}
	entry["children"] = children
	raw, _ = json.Marshal(nav)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root, "0.1.0"); err != nil {
		t.Fatal("generated navigation rejected", err)
	}
	for i := range children {
		children[i].Route = "/" + children[i].EntryID
	}
	raw, _ = json.Marshal(nav)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root, "0.1.0"); err != nil {
		t.Fatal("category path navigation rejected", err)
	}
	children[1].Route = "/character"
	raw, _ = json.Marshal(nav)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root, "0.1.0"); err == nil {
		t.Fatal("wrong category path accepted")
	}
	children[1].Route = "/music"
	children[2].Route = "/projects"
	raw, _ = json.Marshal(nav)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root, "0.1.0"); err == nil {
		t.Fatal("aggregate child route accepted")
	}
}

func TestPackageAcceptsImageNavigationAndRejectsTampering(t *testing.T) {
	root := fixture(t)
	path := filepath.Join(root, "navigation-declaration.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var nav map[string]any
	if err = json.Unmarshal(raw, &nav); err != nil {
		t.Fatal(err)
	}
	nav["schemaVersion"] = 2
	entry := nav["entry"].(map[string]any)
	entry["title"], entry["route"] = "项目管理", ""
	children := []map[string]any{}
	for i, category := range []struct{ id, title string }{
		{"character", "角色设计"}, {"music", "音乐制作"}, {"video", "创意视频"},
		{"ai_short_drama", "短剧制作"}, {"image", "图像创作"},
	} {
		children = append(children, map[string]any{"entryId": category.id, "title": category.title, "route": "/" + category.id, "accessRuleRef": "project-read", "order": i})
	}
	entry["children"] = children
	write := func() {
		t.Helper()
		data, _ := json.Marshal(nav)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write()
	if _, err := Load(root, "0.1.0"); err != nil {
		t.Fatal("current navigation declaration rejected", err)
	}
	children[0] = map[string]any{"entryId": "projects", "title": "全部项目", "route": "/projects", "accessRuleRef": "project-read", "order": 0}
	write()
	if _, err := Load(root, "0.1.0"); err != nil {
		t.Fatal("project directory rejected", err)
	}
	children[0]["route"] = "/character"
	write()
	if _, err := Load(root, "0.1.0"); err == nil {
		t.Fatal("project directory redirected to a character archive")
	}
	children[0]["route"] = "/projects"
	image := children[len(children)-1]
	for _, field := range []string{"route", "entryId", "title", "accessRuleRef", "order"} {
		old := image[field]
		if field == "order" {
			image[field] = 0
		} else {
			image[field] = "/unexpected"
		}
		write()
		if _, err := Load(root, "0.1.0"); err == nil {
			t.Fatalf("tampered image %s accepted", field)
		}
		image[field] = old
	}
}

// Exercise the actual exported release bytes when doing local delivery checks.
func TestPackageLoadsExportedDashboard(t *testing.T) {
	root := os.Getenv("PROJECT_DASHBOARD_TEST_DIR")
	if root == "" {
		t.Skip("no exported delivery supplied")
	}
	version := os.Getenv("PROJECT_DASHBOARD_TEST_VERSION")
	if version == "" {
		t.Fatal("exported delivery version required")
	}
	if _, err := Load(root, version); err != nil {
		t.Fatal(err)
	}
}
