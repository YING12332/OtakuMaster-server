package cloud

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAdminBrowserSession(t *testing.T) {
	c := fixture(t)
	send := func(method, path, body string, cookie *http.Cookie, site string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "https://example.test/api/v1/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if site != "" {
			req.Header.Set("X-Otaku-Admin", "1")
			req.Header.Set("Sec-Fetch-Site", site)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		return c.send(req, "", "")
	}
	login := func() (*http.Cookie, int64) {
		t.Helper()
		w := send("POST", "admin/auth/login", encode(obj{"username": "operator", "password": "test-admin-only"}), nil, "same-origin")
		m := parseResponse(t, w, 200)
		cookies := w.Result().Cookies()
		if len(cookies) != 1 || m["accessToken"] != nil {
			t.Fatal("browser requires cookie-only credentials")
		}
		cookie := cookies[0]
		if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" || cookie.Domain != "" || cookie.Name != "__Host-otaku-admin" || cookie.MaxAge != 28800 {
			t.Fatal("cookie settings")
		}
		expiry := num(m["expiresAt"])
		if remaining := expiry - num(m["serverTime"]); remaining > 28800000 || remaining < 28795000 {
			t.Fatal("wrong lifetime", remaining)
		}
		return cookie, expiry
	}
	cookie, expiry := login()
	for range 2 {
		w := send("GET", "admin/me", "", cookie, "same-origin")
		m := parseResponse(t, w, 200)
		if m["username"] != "operator" || num(m["expiresAt"]) != expiry || len(w.Result().Cookies()) != 0 {
			t.Fatal("session unexpectedly renewed")
		}
	}
	parseResponse(t, send("GET", "admin/me", "", cookie, ""), 401)
	parseResponse(t, send("GET", "me", "", cookie, "same-origin"), 401)
	parseResponse(t, send("POST", "admin/auth/logout", "", cookie, "cross-site"), 403)
	parseResponse(t, send("POST", "admin/auth/logout", "", cookie, "same-site"), 403)
	parseResponse(t, send("GET", "admin/dashboard", "", cookie, "same-origin"), 200)
	w := send("POST", "admin/auth/logout", "", cookie, "same-origin")
	if w.Code != 204 || len(w.Result().Cookies()) != 1 || w.Result().Cookies()[0].MaxAge != -1 {
		t.Fatal("logout did not clear cookie")
	}
	parseResponse(t, send("GET", "admin/me", "", cookie, "same-origin"), 401)

	cookie, _ = login()
	db, err := sql.Open("sqlite3", filepath.Join(c.root, "cloud.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("UPDATE records SET data=json_set(data,'$.expiresAt',?) WHERE kind='session' AND id=?", time.Now().Add(-time.Minute).UnixMilli(), hash([]byte(cookie.Value))); err != nil {
		t.Fatal(err)
	}
	parseResponse(t, send("GET", "admin/me", "", cookie, "same-origin"), 401)
	bearer := c.admin()
	cookie, _ = login()
	w = send("PUT", "admin/me/password", encode(obj{"currentPassword": "test-admin-only", "newPassword": "changed-test-password"}), cookie, "same-origin")
	if w.Code != 204 || len(w.Result().Cookies()) != 1 || w.Result().Cookies()[0].MaxAge != -1 {
		t.Fatal("password change did not clear cookie")
	}
	c.call(401, "GET", "/admin/me", bearer, nil)
	parseResponse(t, send("GET", "admin/me", "", cookie, "same-origin"), 401)
}
