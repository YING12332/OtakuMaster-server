package cloud

import (
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLegacyNestedReleaseSurvivesRestart(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	path := filepath.Join(dir, "version", "android", "android")
	if e := os.MkdirAll(path, 0700); e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(path, "stable.json")
	if e := os.WriteFile(file, []byte(`{"latestVersionName":"3.3.0","latestVersionCode":30300,"minSupportedVersionCode":30000,"forceUpdate":false}`), 0600); e != nil {
		t.Fatal(e)
	}
	var token string
	for i := 0; i < 2; i++ {
		s, err := Open(filepath.Join(dir, "cloud"), filepath.Join(dir, "apks"), filepath.Dir(path))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		router := gin.New()
		s.Register(router)
		c := client{t, router, dir}
		if i == 0 {
			_, token = c.account("persistent")
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
		}
		if c.call(200, "GET", "/version", "", nil)["latestVersionCode"] != float64(30300) {
			t.Fatal("wrong release")
		}
		c.call(200, "GET", "/me", token, nil)
		c.call(400, "GET", "/me?uid=untrusted", token, nil)
		c.call(400, "POST", "/me/deactivate", token, obj{"password": "bad", "uid": "unknown"})
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
func TestCloudContentValidation(t *testing.T) {
	c := fixture(t)
	_, token := c.account("safe-user")
	for i, p := range [][]byte{archive(2, "full", "data"), archive(3, "FULL", "data"), []byte("not a zip")} {
		parseResponse(t, c.upload(token, p, i), 422)
	}
	c.call(400, "GET", "/me/backups?sort=SIZE_ASC", token, nil)
	if c.call(200, "GET", "/me/backup-quota", token, nil)["usedCount"] != float64(0) {
		t.Fatal("bad uploads took quota")
	}
	c.call(400, "GET", "/config?x=1", "", nil)
	w := c.send(httptest.NewRequest("POST", "/api/v1/shares/preview", nil), "", "")
	if w.Code != 415 {
		t.Fatal(w.Code)
	}
}

func TestCanonicalVersionAndFixedDownloadURL(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("OTAKU_PUBLIC_URL", "https://example.test")
	root := t.TempDir()
	dir := filepath.Join(root, "version", "android")
	if err := os.MkdirAll(filepath.Join(dir, "android"), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(path, name string, code int) {
		data := encode(obj{"latestVersionName": name, "latestVersionCode": code, "downloadUrl": "http://example.test/download/latest"})
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "stable.json"), "3.3.0", 30300)
	write(filepath.Join(dir, "android", "stable.json"), "2.1.1", 20101)
	if e := os.MkdirAll(filepath.Join(root, "apks"), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(root, "apks", "OtakuMaster_3.3.0.apk"), []byte("app"), 0600); e != nil {
		t.Fatal(e)
	}
	s, e := Open(filepath.Join(root, "cloud"), filepath.Join(root, "apks"), dir)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	router := gin.New()
	s.Register(router)
	c := client{t, router, root}
	v := c.call(200, "GET", "/version", "", nil)
	if v["downloadUrl"] != "https://example.test/download/OtakuMaster_3.3.0.apk" {
		t.Fatalf("unexpected imported release: %v", v)
	}
	for _, method := range []string{"GET", "HEAD"} {
		w := c.send(httptest.NewRequest(method, "/download/latest", nil), "", "")
		if w.Code != 200 || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("%s: %d %v", method, w.Code, w.Header())
		}
	}
	w := c.send(httptest.NewRequest("GET", "/download/OtakuMaster_3.3.0.apk", nil), "", "")
	if !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatal("fixed APK lost caching")
	}
}
