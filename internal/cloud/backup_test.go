package cloud

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"testing"
)

func archive(v int, kind, content string) []byte {
	b := new(bytes.Buffer)
	w := zip.NewWriter(b)
	m := obj{"formatVersion": v, "backupId": "550e8400-e29b-41d4-a716-446655440000", "createdAt": obj{"timestamp": 1798338600123, "formatted": "anything"}, "app": obj{"versionCode": 30300, "versionName": "3.3.0", "packageName": "com.example.otakumaster"}, "database": obj{"name": "otaku_master.db", "journalMode": "wal", "roomVersion": 1, "sqliteUserVersion": 1}, "statistics": obj{"animeCount": 3, "eventCount": 0, "textEntryCount": 0, "seriesCount": 0}, "files": []obj{{"path": "db/otaku_master.db", "size": len(content), "sha256": fmt.Sprintf("%x", sha256.Sum256([]byte(content)))}}}
	if kind != "" {
		m["backupType"] = kind
	}
	f, _ := w.Create("manifest.json")
	json.NewEncoder(f).Encode(m)
	db, _ := w.Create("db/otaku_master.db")
	db.Write([]byte(content))
	w.Close()
	return b.Bytes()
}
func multipartReq(path, field, file, ct string, data []byte, values map[string]string) *http.Request {
	buf := new(bytes.Buffer)
	w := multipart.NewWriter(buf)
	p, _ := w.CreatePart(textproto.MIMEHeader{"Content-Disposition": {fmt.Sprintf(`form-data; name="%s"; filename="%s"`, field, file)}, "Content-Type": {ct}})
	p.Write(data)
	for k, v := range values {
		w.WriteField(k, v)
	}
	w.Close()
	req := httptest.NewRequest("POST", "/api/v1"+path, buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	return req
}
func (c client) upload(token string, data []byte, i int) *httptest.ResponseRecorder {
	return c.send(multipartReq("/me/backups", "file", "renamed.otaku_backup", "application/zip", data, map[string]string{"note": "secret", "isShared": "true"}), token, fmt.Sprintf("550e8400-e29b-41d4-a716-%012d", i))
}
func parseResponse(t *testing.T, w *httptest.ResponseRecorder, status int) obj {
	t.Helper()
	if w.Code != status {
		t.Fatalf("want %d got %d %.200s", status, w.Code, w.Body.String())
	}
	var v obj
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}
func TestBackupAndGuest(t *testing.T) {
	c := fixture(t)
	_, owner := c.account("owner")
	_, other := c.account("other")
	parseResponse(t, c.upload(owner, archive(2, "", "private"), 1), 422)
	data := archive(2, "ANIME_LIST", "filtered")
	b := parseResponse(t, c.upload(owner, data, 2), 201)["backup"].(obj)
	if b["backupType"] != "ANIME_LIST" || b["backupTime"] != float64(1798338600123) {
		t.Fatal(b)
	}
	parseResponse(t, c.upload(owner, data, 2), 201)
	parseResponse(t, c.upload(owner, data, 3), 409)
	path := "/me/backups/" + b["cloudBackupId"].(string)
	c.call(404, "GET", path, other, nil)
	share := obj{"shareId": b["shareId"]}
	preview := c.call(200, "POST", "/shares/preview", "", share)
	if preview["note"] != nil || preview["originalFileName"] != nil {
		t.Fatal(preview)
	}
	req := httptest.NewRequest("POST", "/api/v1/shares/download", bytes.NewBufferString(encode(share)))
	req.Header.Set("Content-Type", "application/json")
	if w := c.send(req, "", ""); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), data) {
		t.Fatal("download")
	}
	c.call(200, "PATCH", path, owner, obj{"isShared": false})
	c.call(404, "POST", "/shares/download", "", share)
	c.call(200, "PATCH", path, owner, obj{"isShared": true})
	r := c.send(httptest.NewRequest("POST", "/api/v1"+path+"/reset-share-id", nil), owner, "550e8400-e29b-41d4-a716-446655440000")
	newID := parseResponse(t, r, 200)["shareId"]
	c.call(404, "POST", "/shares/preview", "", share)
	c.call(200, "POST", "/shares/preview", "", obj{"shareId": newID})
	c.call(200, "DELETE", path, owner, nil)
	c.call(404, "POST", "/shares/download", "", obj{"shareId": newID})
	b = parseResponse(t, c.upload(owner, archive(1, "", "v1"), 5), 201)["backup"].(obj)
	if b["backupType"] != "FULL" {
		t.Fatal(b)
	}
}
func TestLastQuotaSlot(t *testing.T) {
	c := fixture(t)
	_, token := c.account("limit")
	admin := c.admin()
	c.call(200, "PATCH", "/admin/settings", admin, obj{"defaultCountLimit": 1})
	done := make(chan int, 2)
	for i := 0; i < 2; i++ {
		go func() { done <- c.upload(token, archive(2, "FULL", fmt.Sprint(i)), i).Code }()
	}
	a, b := <-done, <-done
	if !(a == 201 && b == 409 || a == 409 && b == 201) {
		t.Fatal(a, b)
	}
	if c.call(200, "GET", "/me/backups", token, nil)["total"] != float64(1) {
		t.Fatal("quota race")
	}
}
