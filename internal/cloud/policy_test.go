package cloud

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoweredLimitAndAccountRevocation(t *testing.T) {
	c := fixture(t)
	uid, token := c.account("alice")
	admin := c.admin()
	bytes := archive(2, "FULL", "sample")
	c.call(200, "PATCH", "/admin/settings", admin, obj{"defaultBytesLimit": len(bytes)})
	b := parseResponse(t, c.upload(token, bytes, 0), 201)["backup"].(obj)
	c.call(200, "PATCH", "/admin/settings", admin, obj{"defaultBytesLimit": 0})
	if parseResponse(t, c.upload(token, archive(2, "FULL", "different"), 1), 409)["code"] != "QUOTA_BYTES_EXCEEDED" {
		t.Fatal("capacity not enforced")
	}
	c.call(200, "GET", "/me/backups/"+b["cloudBackupId"].(string), token, nil)
	c.call(200, "POST", "/admin/users/"+uid+"/disable", admin, nil)
	c.call(401, "GET", "/me", token, nil)
	c.call(200, "POST", "/admin/users/"+uid+"/enable", admin, nil)
	c.call(404, "POST", "/shares/preview", "", obj{"shareId": b["shareId"]})
	c.call(200, "DELETE", "/admin/backups/"+b["cloudBackupId"].(string), admin, nil)
	if c.call(200, "GET", "/admin/users/"+uid, admin, nil)["quota"].(obj)["usedBytes"] != float64(0) {
		t.Fatal("quota not released")
	}
}
func TestMergePreservesOldID(t *testing.T) {
	c := fixture(t)
	token := c.admin()
	w1 := c.call(201, "POST", "/admin/works", token, obj{"name": "芙莉莲"})
	w2 := c.call(201, "POST", "/admin/works", token, obj{"name": "fulilian"})
	body := obj{"sourceWorkId": w2["workId"], "targetWorkId": w1["workId"]}
	pre := c.call(200, "POST", "/admin/works/merge-preview", token, body)
	body["previewToken"] = pre["previewToken"]
	body["defaultCoverId"] = nil
	req := httptest.NewRequest("POST", "/api/v1/admin/works/merge", strings.NewReader(encode(body)))
	req.Header.Set("Content-Type", "application/json")
	parseResponse(t, c.send(req, token, "12345678-1234-1234-1234-123456789000"), 200)
	if c.call(200, "GET", "/works/"+w2["workId"].(string), "", nil)["workId"] != w1["workId"] {
		t.Fatal("old ID no longer works")
	}
	if c.call(200, "GET", "/works?q=FULILIAN", "", nil)["total"] != float64(1) {
		t.Fatal("lost alias")
	}
}
func TestFailedAdminChangeIsAudited(t *testing.T) {
	c := fixture(t)
	admin := c.admin()
	c.call(400, "PATCH", "/admin/settings", admin, obj{"maxBackupBytes": -1})
	items := c.call(200, "GET", "/admin/audit-logs?success=false", admin, nil)
	if items["total"] != float64(1) {
		t.Fatal("missing failed action", items)
	}
}
func TestWorkIdentityInvalidatesStaleMerge(t *testing.T) {
	c := fixture(t)
	admin := c.admin()
	a := c.call(201, "POST", "/admin/works", admin, obj{"name": "a"})
	b := c.call(201, "POST", "/admin/works", admin, obj{"name": "b"})
	p := obj{"sourceWorkId": a["workId"], "targetWorkId": b["workId"]}
	m := c.call(200, "POST", "/admin/works/merge-preview", admin, p)
	c.call(200, "PATCH", "/admin/works/"+a["workId"].(string), admin, obj{"name": "changed"})
	p["previewToken"] = m["previewToken"]
	p["defaultCoverId"] = nil
	req := httptest.NewRequest("POST", "/api/v1/admin/works/merge", strings.NewReader(encode(p)))
	req.Header.Set("Content-Type", "application/json")
	if parseResponse(t, c.send(req, admin, "12345678-1234-1234-1234-123456789001"), 409)["code"] != "PREVIEW_STALE" {
		t.Fatal("stale preview accepted")
	}
}
