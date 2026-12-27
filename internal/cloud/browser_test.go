package cloud

import (
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
)

// Optional local browser checks. Never point these writes at a live server.
func TestAdminBrowser(t *testing.T) {
	if os.Getenv("OTAKU_BROWSER_TEST") != "1" {
		t.Skip("requires local Chrome and playwright-core")
	}
	c := fixture(t)
	c.account("示例用户")
	admin := c.admin()
	c.call(201, "POST", "/admin/works", admin, obj{"name": "葬送的芙莉莲", "aliases": []string{"fulilian"}})
	srv := httptest.NewServer(c.h)
	defer srv.Close()
	cmd := exec.Command("node", "../../tools/admin-smoke.cjs", srv.URL)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	t.Log(string(out))
}
