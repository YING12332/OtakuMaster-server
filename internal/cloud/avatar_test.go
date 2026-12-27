package cloud

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"net/http/httptest"
	"testing"

	"github.com/HugoSmits86/nativewebp"
	"golang.org/x/image/webp"
)

func avatarData(t *testing.T, size int, blue uint8) []byte {
	t.Helper()
	im := image.NewNRGBA(image.Rect(0, 0, size, size))
	im.Set(5, 7, color.NRGBA{44, 8, blue, 255})
	var b bytes.Buffer
	if err := nativewebp.Encode(&b, im, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func (c client) putAvatar(token string, b []byte, mime string, status int) obj {
	c.t.Helper()
	req := multipartReq("/me/avatar", "image", "avatar.webp", mime, b, nil)
	req.Method = "PUT"
	return parseResponse(c.t, c.send(req, token, ""), status)
}

func (c client) avatar(token string) []byte {
	c.t.Helper()
	w := c.send(httptest.NewRequest("GET", "/api/v1/me/avatar", nil), token, "")
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/webp" || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-Avatar-Version") != hash(w.Body.Bytes()) {
		c.t.Fatal(w.Code, w.Header())
	}
	im, err := webp.Decode(bytes.NewReader(w.Body.Bytes()))
	if err != nil || im.Bounds() != image.Rect(0, 0, 256, 256) {
		c.t.Fatal("invalid avatar", err)
	}
	return w.Body.Bytes()
}

func TestAvatarLifecycle(t *testing.T) {
	c := fixture(t)
	uid, token := c.account("alice")
	_, bob := c.account("bobby")
	admin := c.admin()
	if v, ok := c.call(200, "GET", "/me", token, nil)["avatarVersion"]; !ok || v != nil {
		t.Fatal("expected null avatarVersion")
	}
	c.call(404, "GET", "/me/avatar", token, nil)
	c.call(401, "GET", "/me/avatar", "", nil)
	c.call(403, "GET", "/me/avatar", admin, nil)
	c.call(200, "PATCH", "/admin/settings", admin, obj{"defaultBytesLimit": 0})
	first := avatarData(t, 256, 11)
	c.putAvatar("", first, "image/webp", 401)
	p := c.putAvatar(token, first, "image/webp", 200)
	if p["uid"] != uid || p["avatarVersion"] != hash(c.avatar(token)) {
		t.Fatal(p)
	}
	c.call(404, "GET", "/me/avatar", bob, nil)
	c.call(400, "GET", "/me/avatar?uid="+uid, bob, nil)
	c.call(204, "DELETE", "/me/avatar", bob, nil)
	if c.putAvatar(token, first, "image/webp", 200)["avatarVersion"] != p["avatarVersion"] {
		t.Fatal("unstable version")
	}
	q := c.putAvatar(token, avatarData(t, 256, 12), "image/webp", 200)
	if q["avatarVersion"] == p["avatarVersion"] || q["avatarVersion"] != hash(c.avatar(token)) {
		t.Fatal("replacement failed")
	}
	if c.call(200, "GET", "/me/backup-quota", token, nil)["usedBytes"] != float64(0) {
		t.Fatal("avatar charged to quota")
	}
	c.call(204, "POST", "/me/deactivate", token, obj{"password": "valid-TestPass123"})
	c.call(401, "GET", "/me/avatar", token, nil)
	c.call(200, "POST", "/admin/users/"+uid+"/restore", admin, nil)
	login := c.call(200, "POST", "/auth/login", "", obj{"username": "alice", "password": "valid-TestPass123"})
	token = login["accessToken"].(string)
	if login["user"].(obj)["avatarVersion"] != q["avatarVersion"] || hash(c.avatar(token)) != q["avatarVersion"] {
		t.Fatal("avatar not restored")
	}
	c.call(204, "DELETE", "/me/avatar", token, nil)
	c.call(204, "DELETE", "/me/avatar", token, nil)
	c.call(404, "GET", "/me/avatar", token, nil)
	if c.call(200, "GET", "/me", token, nil)["avatarVersion"] != nil {
		t.Fatal("stale version")
	}
}

func TestAvatarValidation(t *testing.T) {
	c := fixture(t)
	_, token := c.account("avatar-owner")
	good := avatarData(t, 256, 100)
	withMeta := append(bytes.Clone(good), []byte("EXIF\x06\x00\x00\x00secret")...)
	binary.LittleEndian.PutUint32(withMeta[4:], uint32(len(withMeta)-8))
	p := c.putAvatar(token, withMeta, "image/webp", 200)
	if bytes.Contains(c.avatar(token), []byte("secret")) {
		t.Fatal("metadata preserved")
	}
	c.putAvatar(token, good, "image/jpeg", 415)
	c.putAvatar(token, make([]byte, (512<<10)+1), "image/webp", 413)
	c.putAvatar(token, []byte("fake"), "image/webp", 422)
	small := avatarData(t, 128, 10)
	c.putAvatar(token, small, "image/webp", 422)
	ext := append(bytes.Clone(good[:12]), []byte("VP8X\x0a\x00\x00\x00\x00\x00\x00\x00\xff\x00\x00\xff\x00\x00")...)
	mismatch := append(bytes.Clone(ext), small[12:]...)
	binary.LittleEndian.PutUint32(mismatch[4:], uint32(len(mismatch)-8))
	c.putAvatar(token, mismatch, "image/webp", 422)
	animated := append(ext, good[12:]...)
	animated[20] = 2
	binary.LittleEndian.PutUint32(animated[4:], uint32(len(animated)-8))
	c.putAvatar(token, animated, "image/webp", 422)
	if hash(c.avatar(token)) != p["avatarVersion"] {
		t.Fatal("failed upload changed avatar")
	}
}
