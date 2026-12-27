package cloud

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRuntimeLogPrivacyAndRotation(t *testing.T) {
	c := fixture(t)
	_, user := c.account("secret-user")
	admin := c.admin()
	const path = "/admin/runtime-logs"
	c.call(401, "GET", path, "", nil)
	c.call(403, "GET", path, user, nil)
	w := c.send(httptest.NewRequest("GET", "/api/v1/me/backups/secret-backup", nil), user, "")
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
	id := w.Header().Get("X-Request-Id")
	c.call(400, "GET", "/me?note=secret-note", user, nil)
	c.call(400, "GET", path+"?level=DEBUG", admin, nil)
	logs := c.call(200, "GET", path+"?level=WARN&q="+id, admin, nil)
	items := logs["items"].([]any)
	if len(items) != 1 || items[0].(M)["status"] != float64(404) || items[0].(M)["errorCode"] != "NOT_FOUND" {
		t.Fatal(logs)
	}
	all := c.call(200, "GET", path, admin, nil)
	if all["total"] != c.call(200, "GET", path, admin, nil)["total"] {
		t.Fatal("log viewer generated log entries")
	}
	data, err := os.ReadFile(filepath.Join(c.root, "runtime.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"secret-", user, admin, "valid-TestPass123", "/runtime-logs"} {
		if bytes.Contains(data, []byte(s)) || strings.Contains(encode(all), s) {
			t.Fatal("private information in logs")
		}
	}
	var l serviceLog
	l.open(c.root)
	if l.total == 0 {
		t.Fatal("logs did not persist")
	}
	for i := 0; i < logLimit+2; i++ {
		l.remember(M{"message": "test"})
	}
	if len(l.recent) != logLimit {
		t.Fatal("unbounded log")
	}
	if err := os.Truncate(l.path, logBytes); err != nil {
		t.Fatal(err)
	}
	l.event("INFO", "rotated")
	if st, e := os.Stat(l.path + ".1"); e != nil || st.Size() != logBytes {
		t.Fatal(e)
	}
}

// Optional end-to-end check. Read the original APKs without copying them
// into the repo, and migrate a fresh database twice.
func TestReleaseArchiveFixture(t *testing.T) {
	dir := os.Getenv("OTAKU_APK_FIXTURE")
	if dir == "" {
		t.Skip("set OTAKU_APK_FIXTURE to the legacy APK directory")
	}
	root := t.TempDir()
	t.Setenv("OTAKU_ADMIN_USERNAME", "operator")
	t.Setenv("OTAKU_ADMIN_PASSWORD", "test-admin-only")
	if err := os.WriteFile(filepath.Join(root, "stable.json"), []byte(`{"latestVersionName":"3.3.0","latestVersionCode":30300}`), 0600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		s, err := Open(root, dir, root)
		if err != nil {
			t.Fatal(err)
		}
		router := gin.New()
		s.Register(router)
		c := client{t, router, root}
		admin := c.admin()
		records := c.call(200, "GET", "/admin/releases?state=ARCHIVED&pageSize=100", admin, nil)["items"].([]any)
		if len(records) != 18 {
			t.Fatalf("got %d historical releases", len(records))
		}
		for _, v := range records {
			info := v.(M)["version"].(M)
			if info["releaseNotes"] == "" || num(info["apkSizeBytes"]) <= 0 {
				t.Fatal(info)
			}
			w := c.send(httptest.NewRequest("HEAD", "/download/"+apkName(info), nil), "", "")
			if w.Code != 200 {
				t.Fatal(w.Code)
			}
		}
		if c.call(200, "GET", "/version", "", nil)["latestVersionName"] != "3.3.0" {
			t.Fatal("changed current")
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestImportHistory(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "apks")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OTAKU_ADMIN_PASSWORD", "test-admin-only")
	t.Setenv("OTAKU_ADMIN_USERNAME", "operator")
	s, err := Open(root, dir, root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	stable := []byte(`{"latestVersionName":"3.3.0","latestVersionCode":30300,"releaseNotes":"keep"}`)
	if err := os.WriteFile(filepath.Join(root, "stable.json"), stable, 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.importVersion(); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, name := range []string{"AndroidManifest.xml", "classes.dex"} {
		f, _ := z.Create(name)
		f.Write([]byte("fixture"))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"3.2.0", "3.1.0"} {
		if err := os.WriteFile(filepath.Join(dir, "OtakuMaster_"+name+".apk"), buf.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	list := []historicalAPK{{"3.2.0", 30200, "com.ying.otakumaster", hash(buf.Bytes()), "版本说明"}, {"3.1.0", 30100, "test", "mismatch", "bad"}, {"3.3.0", 30300, "test", "bad", "override"}}
	data, _ := json.Marshal(list)
	for i := 0; i < 2; i++ {
		if err := s.importHistory(data); err != nil {
			t.Fatal(err)
		}
	}
	router := gin.New()
	s.Register(router)
	c := client{t, router, root}
	admin := c.admin()
	if c.call(200, "GET", "/version", "", nil)["releaseNotes"] != "keep" {
		t.Fatal("overwrote current")
	}
	records := c.call(200, "GET", "/admin/releases", admin, nil)["items"].([]any)
	if len(records) != 2 || records[0].(M)["state"] != "CURRENT" {
		t.Fatal(records)
	}
	old := records[1].(M)
	if old["state"] != "ARCHIVED" || old["publishedAt"] != nil || old["fileModifiedAt"] == nil || old["version"].(M)["releaseNotes"] != "版本说明" {
		t.Fatal(old)
	}
	c.call(409, "DELETE", "/admin/releases/"+old["releaseId"].(string), admin, nil)
	if w := c.send(httptest.NewRequest("GET", "/download/OtakuMaster_3.2.0.apk", nil), "", ""); !bytes.Equal(w.Body.Bytes(), buf.Bytes()) {
		t.Fatal("historical download failed")
	}
}
