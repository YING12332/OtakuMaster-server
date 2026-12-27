package cloud

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAdminAssets(t *testing.T) {
	c := fixture(t)
	for _, path := range []string{"/admin/", "/admin/app.js", "/admin/style.css"} {
		w := c.send(httptest.NewRequest("GET", path, nil), "", "")
		if w.Code != 200 || w.Body.Len() < 200 || strings.Contains(w.Body.String(), "test-admin-only") || w.Header().Get("Content-Security-Policy") == "" {
			t.Fatal(path, w.Code)
		}
	}
	c.call(401, "GET", "/admin/dashboard", "", nil)
}
