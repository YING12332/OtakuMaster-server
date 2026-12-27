package cloud

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"github.com/HugoSmits86/nativewebp"
	"golang.org/x/image/draw"
	"golang.org/x/image/webp"
	"image"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"
)

var widths = map[string]int{"STANDARD": 600, "MEDIUM": 300, "SMALL": 160}

func (r *request) imagePath(id, size string) string {
	return filepath.Join(r.s.root, "covers", id+"-"+size+".webp")
}
func validStatic(b []byte, width, height int) bool {
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" || int(binary.LittleEndian.Uint32(b[4:8])) != len(b)-8 {
		return false
	}
	found := false
	for at := 12; at < len(b); {
		if at+8 > len(b) {
			return false
		}
		kind := string(b[at : at+4])
		n := int(binary.LittleEndian.Uint32(b[at+4 : at+8]))
		padded := n + n%2
		if kind == "ANIM" || kind == "ANMF" || padded > len(b)-at-8 {
			return false
		}
		if kind == "VP8X" && (at != 12 || n != 10 || b[at+8]&2 != 0) {
			return false
		}
		// For extended WebP, DecodeConfig only reports the canvas. Check the
		// actual frame dimensions too, before allocating decoded pixel data.
		if kind == "VP8 " || kind == "VP8L" {
			if found {
				return false
			}
			header := bytes.Clone(b[:12])
			binary.LittleEndian.PutUint32(header[4:8], uint32(12+padded))
			frame := io.MultiReader(bytes.NewReader(header), bytes.NewReader(b[at:at+8+padded]))
			cfg, err := webp.DecodeConfig(frame)
			if err != nil || cfg.Width != width || cfg.Height != height {
				return false
			}
			found = true
		}
		at += 8 + padded
	}
	return found
}
func decodeStaticImage(f upload, width, height int) (image.Image, string) {
	if f.Mime != "image/webp" {
		return nil, "UNSUPPORTED_MEDIA_TYPE"
	}
	b, e := os.ReadFile(f.Path)
	must(e)
	cfg, e := webp.DecodeConfig(bytes.NewReader(b))
	if e != nil || cfg.Width != width || cfg.Height != height || !validStatic(b, width, height) {
		return nil, "INVALID_IMAGE"
	}
	img, e := webp.Decode(bytes.NewReader(b))
	if e != nil || img.Bounds().Dx() != width || img.Bounds().Dy() != height {
		return nil, "INVALID_IMAGE"
	}
	return img, ""
}
func (r *request) prepareImage(f upload) (M, string) {
	img, code := decodeStaticImage(f, 600, 900)
	if code != "" {
		return nil, code
	}
	// Re-encode the pixels without client file names or EXIF metadata.
	id := random(16)
	m := M{"coverId": id, "width": 600, "height": 900, "workIds": []string{}, "state": "PUBLIC", "createdAt": millis(), "updatedAt": millis()}
	var sum int64
	for _, size := range []string{"STANDARD", "MEDIUM", "SMALL"} {
		width := widths[size]
		var out image.Image = img
		if width != 600 {
			dst := image.NewNRGBA(image.Rect(0, 0, width, width*3/2))
			draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
			out = dst
		}
		var enc bytes.Buffer
		must(nativewebp.Encode(&enc, out, &nativewebp.Options{CompressionLevel: nativewebp.BestSpeed}))
		sum += int64(enc.Len())
		m["hash"+size] = hash(enc.Bytes())
		if width == 600 {
			m["sizeBytes"] = enc.Len()
			m["sha256"] = hash(enc.Bytes())
			for _, kind := range []string{"cover", "pendingImage"} {
				matches := r.rows(kind, "AND json_extract(data,'$.sha256')=?", m["sha256"])
				if len(matches) > 0 {
					if matches[0]["state"] == "HIDDEN" {
						return nil, "STATE_CONFLICT"
					}
					return matches[0], ""
				}
			}
		}
		tmp, e := os.CreateTemp(filepath.Join(r.s.root, "tmp"), "webp-")
		must(e)
		r.cleanup = append(r.cleanup, func() { os.Remove(tmp.Name()) })
		_, e = tmp.Write(enc.Bytes())
		must(tmp.Close())
		must(e)
		r.diskCheck(0)
		r.adopt(tmp.Name(), r.imagePath(id, size))
	}
	m["totalBytes"] = sum
	return m, ""
}
func (r *request) removeImageFiles(id string) {
	r.after = append(r.after, func() {
		for size := range widths {
			os.Remove(r.imagePath(id, size))
		}
	})
}
func (r *request) image(id, size string, private bool) any {
	check(widths[size] > 0)
	if !private {
		tag := fmt.Sprintf(`"%s-%s"`, id, size)
		r.Header("ETag", tag)
		r.Header("Cache-Control", "public, max-age=0, must-revalidate")
		if r.GetHeader("If-None-Match") == tag {
			r.status = 304
			return func() { r.Status(304) }
		}
	}
	return r.file(r.imagePath(id, size), "image/webp")
}
func (r *request) publishImage(w, c M) {
	id, work := str(c["coverId"]), str(w["workId"])
	if c["state"] != "PUBLIC" {
		fail(409, "STATE_CONFLICT")
	}
	c["workIds"] = unique(stringsOf(c["workIds"]), work)
	w["public"] = unique(stringsOf(w["public"]), id)
	r.save("cover", id, c)
	r.remove("pendingImage", id)
	r.updateWork(w)
}
func (r *request) target(name string) M {
	a := r.candidates(name)
	if len(a) == 0 {
		return r.newWork(name, []string{})
	}
	if len(a) > 1 {
		fail(409, "NAME_CONFLICT")
	}
	return r.work(a[0], true)
}
func contribute(r *request) any {
	r.limit("contribute"+r.uid, 10, time.Minute)
	if r.actor["canContribute"] != true {
		fail(403, "CONTRIBUTION_DISABLED")
	}
	fs, b := r.multipart("image", "name", num(r.settings["maxCoverBytes"]), 1)
	if r.actor["canContribute"] != true {
		fail(403, "CONTRIBUTION_DISABLED")
	}
	name := text(b["name"], 120)
	c, code := r.prepareImage(fs[0])
	if code == "UNSUPPORTED_MEDIA_TYPE" {
		fail(415, code)
	}
	if code == "STATE_CONFLICT" {
		fail(409, code)
	}
	if code != "" {
		fail(422, code)
	}
	mode := r.settings["reviewMode"]
	review := mode == "ALL" || mode == "NORMAL_ONLY" && r.actor["level"] == "NORMAL"
	candidates := r.candidates(name)
	ambiguous := len(candidates) > 1
	r.status = 202
	accepted := M{"accepted": true}
	cid := str(c["coverId"])
	if len(candidates) == 1 && slices.Contains(stringsOf(c["workIds"]), candidates[0]) {
		return accepted
	}
	if review || ambiguous {
		for _, sub := range r.all("submission") {
			if sub["cid"] == cid && normalize(str(sub["name"])) == normalize(name) {
				return accepted
			}
		}
		id := random(16)
		m := M{"submissionId": id, "name": name, "cid": cid, "needsReview": review, "submittedAt": millis(), "needsMatch": ambiguous}
		if review {
			m["submitter"] = fields(r.actor, "uid username")
		}
		if r.read("cover", cid) == nil {
			r.save("pendingImage", cid, c)
		}
		r.save("submission", id, m)
	} else {
		r.publishImage(r.target(name), c)
	}
	return accepted
}
func (r *request) submission(m M, detail bool) M {
	out := fields(m, "submissionId name needsReview needsMatch submittedAt")
	out["candidateWorkIds"] = r.candidates(str(m["name"]))
	if detail && m["needsReview"] == true {
		out["submitter"] = m["submitter"]
	}
	return out
}
func submissions(r *request) any {
	r.queries("page pageSize needsReview needsMatch")
	out := []M{}
	for _, m := range r.all("submission") {
		if !r.boolMatch(m, "needsReview") || !r.boolMatch(m, "needsMatch") {
			continue
		}
		out = append(out, r.submission(m, false))
	}
	return r.page(out, "submittedAt", false)
}
func (r *request) boolMatch(m M, key string) bool {
	v := r.Query(key)
	check(one(v, "", "true", "false"))
	return v == "" || m[key] == (v == "true")
}
func resolveSubmission(r *request) any {
	id := r.Param("submissionId")
	m := r.get("submission", id)
	cid := str(m["cid"])
	b := r.json("action workId newWorkName")
	action := str(b["action"])
	r.remove("submission", id)
	if one(action, "CANCEL", "REJECT") {
		check(len(b) == 1)
		res := "CANCELLED"
		if action == "REJECT" {
			res = "REJECTED"
		}
		if r.read("cover", cid) == nil && len(r.rows("submission", "AND json_extract(data,'$.cid')=?", cid)) == 0 {
			r.remove("pendingImage", cid)
			r.removeImageFiles(cid)
		}
		return M{"result": res, "workId": nil, "coverId": nil}
	}
	check(len(b) <= 2 && (action == "APPROVE" && m["needsReview"] == true || action == "ASSIGN" && m["needsReview"] == false))
	var w M
	if a, ok := b["workId"]; ok {
		w = r.work(text(a, 128), true)
	} else if a, ok := b["newWorkName"]; ok {
		w = r.newWork(text(a, 120), []string{})
	} else {
		w = r.target(str(m["name"]))
	}
	c := r.read("cover", cid)
	if c == nil {
		c = r.get("pendingImage", cid)
	}
	r.publishImage(w, c)
	return M{"result": "PUBLISHED", "workId": w["workId"], "coverId": cid}
}
func (r *request) coverInfo(c M) M {
	if !r.admin {
		return fields(c, "coverId width height updatedAt")
	}
	out := fields(c, "coverId width height state workIds updatedAt sizeBytes sha256")
	refs := []string{}
	for _, id := range stringsOf(c["workIds"]) {
		if r.get("work", id)["defaultCoverId"] == c["coverId"] {
			refs = append(refs, id)
		}
	}
	out["defaultFor"] = refs
	return out
}
func (r *request) impact(c M) M {
	id := str(c["coverId"])
	affected := []M{}
	revisions := []int64{num(c["updatedAt"])}
	for _, wid := range stringsOf(c["workIds"]) {
		w := r.get("work", wid)
		revisions = append(revisions, num(w["updatedAt"]))
		next := w["defaultCoverId"]
		if next == id {
			next = nil
			for _, other := range stringsOf(w["public"]) {
				if other != id {
					next = other
					break
				}
			}
		}
		affected = append(affected, M{"workId": wid, "name": w["name"], "wasDefault": w["defaultCoverId"] == id, "nextDefaultCoverId": next})
	}
	return M{"coverId": id, "affected": affected, "revision": revisions}
}
func setImageState(r *request) any {
	id := r.Param("coverId")
	c := r.get("cover", id)
	state := "DELETE"
	var impact M
	if r.Request.Method == "DELETE" {
		impact = r.impact(c)
		r.confirm(r.GetHeader("X-Preview-Token"), impact)
	} else {
		state = str(r.json("state")["state"])
		check(one(state, "PUBLIC", "HIDDEN"))
	}
	for _, wid := range stringsOf(c["workIds"]) {
		w := r.get("work", wid)
		ids := stringsOf(w["public"])
		if state == "PUBLIC" {
			ids = unique(ids, id)
		} else {
			ids = slices.DeleteFunc(ids, func(v string) bool { return v == id })
		}
		w["public"] = ids
		r.updateWork(w)
	}
	if state == "DELETE" {
		for _, m := range r.all("submission") {
			if m["cid"] == id {
				r.remove("submission", str(m["submissionId"]))
			}
		}
		r.remove("cover", id)
		r.removeImageFiles(id)
		delete(impact, "revision")
		return impact
	}
	c["state"] = state
	c["updatedAt"] = millis()
	r.save("cover", id, c)
	return r.coverInfo(c)
}
