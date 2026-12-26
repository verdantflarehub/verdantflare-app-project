package dashboard

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path"
	"regexp"
	"strings"

	"github.com/verdantflarehub/verdantflare-app-project/internal/strictjson"
)

type Assets struct {
	declaration, index []byte
	navigation         []byte
	files              map[string][]byte
}
type declaration struct {
	SchemaVersion int    `json:"schemaVersion"`
	AppID         string `json:"appId"`
	AppVersion    string `json:"appVersion"`
	Dashboard     struct {
		EntryRef             string   `json:"entryRef"`
		ArtifactDigest       string   `json:"artifactDigest"`
		Adapter              string   `json:"adapter"`
		SDKMajor             int      `json:"sdkMajor"`
		MinimumSDKVersion    string   `json:"minimumSdkVersion"`
		RequiredCapabilities []string `json:"requiredCapabilities"`
		OptionalCapabilities []string `json:"optionalCapabilities"`
		AppAPIPolicyRef      string   `json:"appApiPolicyRef"`
		KeepAlive            bool     `json:"keepAlive"`
	} `json:"dashboard"`
}

var safeName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/-]{0,255}$`)

func validName(name string) bool {
	return safeName.MatchString(name) && path.Clean(name) == name && !strings.Contains(name, "//") && !strings.Contains(name, "/.")
}
func hash(data []byte) string { h := sha256.Sum256(data); return hex.EncodeToString(h[:]) }

func Load(root, version string) (*Assets, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, errors.New("dashboard assets unavailable")
	}
	defer r.Close()
	read := func(name string, max int64) ([]byte, error) {
		f, err := r.Open(name)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, max+1))
		if err != nil || int64(len(b)) > max {
			return nil, errors.New("invalid dashboard asset size")
		}
		return b, nil
	}
	d, err := read("dashboard-declaration.json", 64<<10)
	if err != nil {
		return nil, err
	}
	index, err := read("asset-index.json", 64<<10)
	if err != nil {
		return nil, err
	}
	var metadata declaration
	if strictjson.Decode(bytes.NewReader(d), 64<<10, &metadata) != nil || metadata.SchemaVersion != 1 || metadata.AppID != "project" || metadata.AppVersion != version ||
		metadata.Dashboard.EntryRef != "dashboard/index.html" || metadata.Dashboard.Adapter != "wujie" || metadata.Dashboard.SDKMajor != 1 ||
		metadata.Dashboard.MinimumSDKVersion != "1.1.0" ||
		(metadata.Dashboard.AppAPIPolicyRef != "project-dashboard-v1" && metadata.Dashboard.AppAPIPolicyRef != "project-set-review-v1" && metadata.Dashboard.AppAPIPolicyRef != "project-character-bridge-v1" && metadata.Dashboard.AppAPIPolicyRef != "project-character-cards-v1" && metadata.Dashboard.AppAPIPolicyRef != "project-production-v1") || metadata.Dashboard.ArtifactDigest != "sha256:"+hash(index) {
		return nil, errors.New("invalid dashboard declaration")
	}
	var entries struct {
		SchemaVersion int               `json:"schemaVersion"`
		Files         map[string]string `json:"files"`
	}
	if strictjson.Decode(bytes.NewReader(index), 64<<10, &entries) != nil || entries.SchemaVersion != 1 || len(entries.Files) < 1 || len(entries.Files) > 256 || entries.Files["index.html"] == "" {
		return nil, errors.New("invalid dashboard index")
	}
	navigation, err := read("navigation-declaration.json", 64<<10)
	if err != nil {
		return nil, err
	}
	var nav struct {
		SchemaVersion  int    `json:"schemaVersion"`
		AppID          string `json:"appId"`
		AppVersion     string `json:"appVersion"`
		ArtifactDigest string `json:"artifactDigest"`
		Entry          struct {
			EntryID       string             `json:"entryId"`
			Title         string             `json:"title"`
			IconRef       string             `json:"iconRef"`
			Route         string             `json:"route"`
			AccessRuleRef string             `json:"accessRuleRef"`
			Children      *[]navigationChild `json:"children,omitempty"`
		} `json:"entry"`
	}
	if strictjson.Decode(bytes.NewReader(navigation), 64<<10, &nav) != nil || nav.AppID != metadata.AppID || nav.AppVersion != version || nav.ArtifactDigest != metadata.Dashboard.ArtifactDigest || nav.Entry.EntryID != "main" || (nav.Entry.Title != "项目管理" && !(version == "0.1.0" && nav.Entry.Title == "项目")) || nav.Entry.IconRef != "folder" || nav.Entry.AccessRuleRef != "project-read" || !validProjectNavigation(nav.SchemaVersion, nav.Entry.Route, nav.Entry.Children) {
		return nil, errors.New("invalid navigation declaration")
	}
	a := &Assets{declaration: d, index: index, navigation: navigation, files: map[string][]byte{}}
	for name, digest := range entries.Files {
		if !validName(name) || MIME(name) == "" {
			return nil, errors.New("invalid dashboard path")
		}
		b, err := read(name, 4<<20)
		if err != nil || hash(b) != digest {
			return nil, errors.New("dashboard integrity check failed")
		}
		a.files[name] = b
	}
	return a, nil
}

type navigationChild struct {
	EntryID       string `json:"entryId"`
	Title         string `json:"title"`
	Route         string `json:"route"`
	AccessRuleRef string `json:"accessRuleRef"`
	Order         int    `json:"order"`
}

func validProjectNavigation(schema int, route string, children *[]navigationChild) bool {
	if schema == 1 {
		return route == "/" && children == nil
	}
	if schema != 2 || route != "" || children == nil || (len(*children) != 4 && len(*children) != 5) {
		return false
	}
	if len(*children) == 5 && (*children)[0].EntryID == "script" {
		current := []navigationChild{
			{"script", "剧本创作", "/script", "project-read", 0},
			{"ai_short_drama", "影视剧制作", "/ai_short_drama", "project-read", 1},
			{"video", "创意视频", "/video", "project-read", 2},
			{"music", "音乐制作", "/music", "project-read", 3},
			{"image", "图像创作", "/image", "project-read", 4},
		}
		for i, child := range *children {
			if child != current[i] {
				return false
			}
		}
		return true
	}
	expected := []navigationChild{
		{"character", "角色设计", "/projects?category=character", "project-read", 0},
		{"music", "音乐制作", "/projects?category=music", "project-read", 1},
		{"video", "创意视频", "/projects?category=video", "project-read", 2},
		{"ai_short_drama", "短剧制作", "/projects?category=ai_short_drama", "project-read", 3},
	}
	// Keep immutable four-category releases readable while accepting the
	// current image category only at its declared path and position.
	if len(*children) == 5 {
		// The current directory replaces the standalone character entry.
		// Published releases still need their exact previous child declaration.
		if (*children)[0].EntryID == "projects" {
			expected[0] = navigationChild{"projects", "全部项目", "/projects", "project-read", 0}
		}
		expected = append(expected, navigationChild{"image", "图像创作", "/image", "project-read", 4})
	}
	if len(*children) == 4 && (*children)[0].EntryID == "music" {
		return (*children)[0] == (navigationChild{"music", "音乐制作", "/music", "project-read", 0}) &&
			(*children)[1] == (navigationChild{"video", "创意视频", "/video", "project-read", 1}) &&
			(*children)[2] == (navigationChild{"ai_short_drama", "影视剧制作", "/ai_short_drama", "project-read", 2}) &&
			(*children)[3] == (navigationChild{"image", "图像创作", "/image", "project-read", 3})
	}
	for i, child := range *children {
		// Current declarations use category paths. Existing immutable releases
		// retain their original query routes and must remain loadable.
		want := expected[i]
		if child.Route == "/"+want.EntryID {
			child.Route = want.Route
		}
		if child != want {
			return false
		}
	}
	return true
}
func MIME(name string) string {
	switch path.Ext(name) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	}
	return ""
}
func (a *Assets) Declaration() []byte { return a.declaration }
func (a *Assets) Index() []byte       { return a.index }
func (a *Assets) Navigation() []byte  { return a.navigation }
func (a *Assets) File(name string) ([]byte, string, bool) {
	if !validName(name) {
		return nil, "", false
	}
	data, ok := a.files[name]
	return data, MIME(name), ok
}
