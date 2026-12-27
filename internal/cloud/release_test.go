package cloud

import (
	"archive/zip"
	"bytes"
	"fmt"
	"github.com/gin-gonic/gin"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestDocumentedRoutes(t *testing.T) {
	c := fixture(t)
	routes := map[string]bool{"GET /health": true}
	for _, r := range c.h.(*gin.Engine).Routes() {
		routes[r.Method+" "+r.Path] = true
	}
	doc, e := os.ReadFile("../../docs/superpowers/specs/2026-12-27-otakumaster-api.md")
	if e != nil {
		t.Fatal(e)
	}
	matches := regexp.MustCompile("(?m)^\\| (GET|POST|PATCH|PUT|HEAD|DELETE) `([^`]+)`").FindAllStringSubmatch(string(doc), -1)
	if len(matches) != 79 {
		t.Fatal(len(matches))
	}
	for _, m := range matches {
		path := strings.NewReplacer("{", ":", "}", "").Replace(m[2])
		if !routes[m[1]+" "+path] {
			t.Errorf("%s %s missing", m[1], path)
		}
	}
}
func TestReleaseDraftIsolation(t *testing.T) {
	c := fixture(t)
	admin := c.admin()
	buf := new(bytes.Buffer)
	z := zip.NewWriter(buf)
	f, _ := z.Create("AndroidManifest.xml")
	f.Write([]byte("manifest"))
	f, _ = z.Create("classes.dex")
	f.Write([]byte("dex"))
	z.Close()
	req := multipartReq("/admin/releases", "file", "example.apk", "application/vnd.android.package-archive", buf.Bytes(), map[string]string{"versionName": "3.3.0", "versionCode": "30300"})
	draft := parseResponse(t, c.send(req, admin, "00000000-0000-4000-8000-000000000001"), 201)
	if w := c.send(httptest.NewRequest("GET", "/download/latest", nil), "", ""); w.Code != 404 {
		t.Fatal(w.Code)
	}
	path := "/admin/releases/" + draft["releaseId"].(string)
	c.call(200, "PATCH", path, admin, obj{"minSupportedVersionCode": 30000, "minSupportedVersionName": "3.0.0"})
	req = httptest.NewRequest("POST", "/api/v1"+path+"/publish", strings.NewReader(`{"expectedCurrentId":null}`))
	req.Header.Set("Content-Type", "application/json")
	parseResponse(t, c.send(req, admin, "00000000-0000-4000-8000-000000000002"), 200)
	if c.call(200, "GET", "/version?currentVersionCode=29999", "", nil)["forceUpdate"] != true {
		t.Fatal("must update")
	}
	req = httptest.NewRequest("GET", "/download/latest", nil)
	req.Header.Set("Range", "bytes=0-1")
	if w := c.send(req, "", ""); w.Code != 206 || w.Body.String() != "PK" {
		t.Fatal(w.Code)
	}
	if w := c.send(httptest.NewRequest("HEAD", "/download/latest", nil), "", ""); w.Code != 200 || w.Body.Len() != 0 {
		t.Fatal(w.Code)
	}
}
func TestMaintenance(t *testing.T) {
	c := fixture(t)
	admin := c.admin()
	_, token := c.account("avatar-snapshot")
	c.putAvatar(token, avatarData(t, 256, 76), "image/webp", 200)
	want := c.avatar(token)
	c.call(200, "GET", "/admin/dashboard", admin, nil)
	c.call(200, "GET", "/admin/audit-logs", admin, nil)
	for i, typ := range []string{"VERIFY_FILES", "BACKUP"} {
		req := httptest.NewRequest("POST", "/api/v1/admin/jobs", strings.NewReader(encode(obj{"type": typ})))
		req.Header.Set("Content-Type", "application/json")
		j := parseResponse(t, c.send(req, admin, fmt.Sprintf("01000000-0000-4000-8000-%012d", i)), 202)
		for k := 0; k < 100; k++ {
			time.Sleep(20 * time.Millisecond)
			j = c.call(200, "GET", "/admin/jobs/"+j["jobId"].(string), admin, nil)
			if j["state"] == "SUCCEEDED" {
				break
			}
		}
		if j["state"] != "SUCCEEDED" {
			t.Fatal(j)
		}
		if typ == "BACKUP" {
			p := filepath.Join(os.Getenv("OTAKU_SNAPSHOT_DIR"), j["result"].(obj)["snapshotId"].(string)+".zip")
			z, err := zip.OpenReader(p)
			if err != nil {
				t.Fatal(err)
			}
			defer z.Close()
			db, e := fs.ReadFile(&z.Reader, "cloud/cloud.db")
			if e != nil {
				t.Fatal(e)
			}
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "cloud.db"), db, 0600); err != nil {
				t.Fatal(err)
			}
			s, err := Open(root, root+"/apks", root+"/version")
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			router := gin.New()
			s.Register(router)
			restored := client{t, router, root}
			if !bytes.Equal(restored.avatar(token), want) {
				t.Fatal("snapshot lost avatar")
			}
		}
	}
}
