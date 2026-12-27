package cloud

import (
	"bytes"
	"github.com/HugoSmits86/nativewebp"
	"golang.org/x/image/webp"
	"image"
	"image/color"
	"net/http/httptest"
	"testing"
)

func picture(t *testing.T, blue uint8) []byte {
	im := image.NewNRGBA(image.Rect(0, 0, 600, 900))
	im.Set(10, 10, color.NRGBA{30, 12, blue, 255})
	var b bytes.Buffer
	if err := nativewebp.Encode(&b, im, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func TestReviewDeletionAndFallback(t *testing.T) {
	c := fixture(t)
	admin := c.admin()
	_, user := c.account("uploader")
	c.call(200, "PATCH", "/admin/settings", admin, obj{"reviewMode": "ALL"})
	uploadPic := func(data []byte, name string, token string, status int) {
		req := multipartReq("/covers/contributions", "image", "pic.webp", "image/webp", data, map[string]string{"name": name})
		parseResponse(t, c.send(req, token, ""), status)
	}
	img := picture(t, 20)
	uploadPic(img, "first", "", 401)
	uploadPic(img, "first", user, 202)
	pending := c.call(200, "GET", "/admin/submissions", admin, nil)["items"].([]any)[0].(obj)
	path := "/admin/submissions/" + pending["submissionId"].(string)
	if pending["submitter"] != nil || c.call(200, "GET", path, admin, nil)["submitter"] == nil {
		t.Fatal(pending)
	}
	result := c.call(200, "POST", path+"/resolve", admin, obj{"action": "APPROVE"})
	c.call(404, "GET", path, admin, nil)
	workID := result["workId"].(string)
	coverID := result["coverId"].(string)
	c.call(200, "PATCH", "/admin/works/"+workID, admin, obj{"aliases": []string{"fulilian"}})
	c.call(200, "PATCH", "/admin/settings", admin, obj{"reviewMode": "NONE"})
	uploadPic(img, "second", user, 202)
	uploadPic(picture(t, 50), "Fulilian", user, 202)
	a := c.call(200, "GET", "/works/"+workID, "", nil)
	if a["coverCount"] != float64(2) || a["defaultCoverId"] != coverID {
		t.Fatal(a)
	}
	w := c.send(httptest.NewRequest("GET", "/api/v1/covers/"+coverID+"/image?size=SMALL", nil), "", "")
	cfg, err := webp.DecodeConfig(w.Body)
	if err != nil || cfg.Width != 160 || cfg.Height != 240 {
		t.Fatal(err, cfg)
	}
	cp := "/admin/covers/" + coverID
	pre := c.call(200, "GET", cp+"/deletion-preview", admin, nil)
	if len(pre["affected"].([]any)) != 2 {
		t.Fatal(pre)
	}
	req := httptest.NewRequest("DELETE", "/api/v1"+cp, nil)
	req.Header.Set("X-Preview-Token", pre["previewToken"].(string))
	parseResponse(t, c.send(req, admin, ""), 200)
	c.call(404, "GET", "/covers/"+coverID+"/image", "", nil)
	a = c.call(200, "GET", "/works/"+workID, "", nil)
	if a["coverCount"] != float64(1) || a["defaultCoverId"] == coverID || a["defaultCoverId"] == nil {
		t.Fatal(a)
	}
	b := c.call(200, "GET", "/works?q=second", "", nil)["items"].([]any)[0].(obj)
	if b["defaultCoverId"] != nil {
		t.Fatal(b)
	}
}
