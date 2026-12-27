package cloud

import (
	"bytes"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type client struct {
	t    *testing.T
	h    http.Handler
	root string
}
type obj = map[string]any

func fixture(t *testing.T) client {
	t.Helper()
	gin.SetMode(gin.TestMode)
	root := t.TempDir()
	t.Setenv("OTAKU_ADMIN_PASSWORD", "test-admin-only")
	t.Setenv("OTAKU_ADMIN_USERNAME", "operator")
	t.Setenv("OTAKU_SNAPSHOT_DIR", t.TempDir())
	r := gin.New()
	s, err := Open(root, root+"/apks", root+"/version")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	s.Register(r)
	return client{t, r, root}
}
func (c client) call(status int, method, path, token string, body any) obj {
	c.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			c.t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, "/api/v1"+path, &buf)
	req.Header.Set("Content-Type", "application/json")
	w := c.send(req, token, "")
	if w.Code != status {
		c.t.Fatalf("%s %s got %d want %d: %.300s", method, path, w.Code, status, w.Body.String())
	}
	var result obj
	if status != 204 {
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			c.t.Fatal(err)
		}
	}
	return result
}
func (c client) send(req *http.Request, token, key string) *httptest.ResponseRecorder {
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, req)
	return w
}
func (c client) admin() string {
	return c.call(200, "POST", "/admin/auth/login", "", obj{"username": "operator", "password": "test-admin-only"})["accessToken"].(string)
}
func (c client) account(username string) (string, string) {
	data := obj{"username": username, "password": "valid-TestPass123"}
	uid := c.call(201, "POST", "/auth/register", "", data)["uid"].(string)
	token := c.call(200, "POST", "/auth/login", "", data)["accessToken"].(string)
	return uid, token
}
func TestSessionBoundaries(t *testing.T) {
	c := fixture(t)
	c.call(401, "GET", "/me", "", nil)
	id, user := c.account("TestUser")
	admin := c.admin()
	c.call(403, "GET", "/admin/users", user, nil)
	c.call(409, "POST", "/auth/register", "", obj{"username": "testuser", "password": "abcdefgh"})
	c.call(400, "PATCH", "/admin/settings", admin, obj{"unknown": false})
	c.call(200, "PATCH", "/admin/settings", admin, obj{"defaultCountLimit": 5, "defaultBytesLimit": 10000, "defaultUserLevel": "TRUSTED"})
	c.call(200, "PUT", "/admin/users/"+id+"/quota", admin, obj{"count": obj{"mode": "UNLIMITED", "value": nil}, "bytes": obj{"mode": "LIMIT", "value": 0}})
	q := c.call(200, "GET", "/me/backup-quota", user, nil)
	if q["limitCount"] != nil || q["limitBytes"] != float64(0) {
		t.Fatal(q)
	}
	if c.call(200, "GET", "/me", user, nil)["level"] != "NORMAL" {
		t.Fatal("changed existing account")
	}
	_, another := c.account("后注册")
	if c.call(200, "GET", "/me", another, nil)["level"] != "TRUSTED" {
		t.Fatal("ignored level")
	}
	reset := c.call(200, "POST", "/admin/users/"+id+"/reset-password", admin, nil)
	c.call(401, "GET", "/me", user, nil)
	temp := reset["temporaryPassword"]
	login := c.call(200, "POST", "/auth/login", "", obj{"username": "TestUser", "password": temp})
	token := login["accessToken"].(string)
	c.call(403, "GET", "/me/backup-quota", token, nil)
	c.call(204, "PUT", "/me/password", token, obj{"currentPassword": temp, "newPassword": "new-testpass"})
	c.call(401, "GET", "/me", token, nil)
	token = c.call(200, "POST", "/auth/login", "", obj{"username": "TestUser", "password": "new-testpass"})["accessToken"].(string)
	c.call(204, "POST", "/me/deactivate", token, obj{"password": "new-testpass"})
	c.call(401, "GET", "/me", token, nil)
	c.call(200, "POST", "/admin/users/"+id+"/restore", admin, nil)
	users := c.call(200, "GET", "/admin/users?q=test", admin, nil)
	b, _ := json.Marshal(users)
	if users["total"] != float64(1) || strings.Contains(string(b), "password") {
		t.Fatal(users)
	}
}
