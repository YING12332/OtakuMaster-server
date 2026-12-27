package cloud

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"slices"
)

func imageInput(fs []upload, v M) []any {
	a := []any{v}
	for _, f := range fs {
		a = append(a, f.Digest)
	}
	return a
}
func adminImage(r *request) any {
	fs, b := r.multipart("image", "workId", num(r.settings["maxCoverBytes"]), 1)
	id := r.idempotent(imageInput(fs, b), func() string {
		w := r.work(text(b["workId"], 128), true)
		c, code := r.prepareImage(fs[0])
		switch code {
		case "":
		case "STATE_CONFLICT":
			fail(409, code)
		case "UNSUPPORTED_MEDIA_TYPE":
			fail(415, code)
		default:
			fail(422, code)
		}
		if !slices.Contains(stringsOf(c["workIds"]), str(w["workId"])) {
			r.status = 201
		}
		r.publishImage(w, c)
		return str(c["coverId"])
	})
	return r.coverInfo(r.get("cover", id))
}
func importImages(r *request) any {
	fs, b := r.multipart("image", "workIds", num(r.settings["maxCoverBytes"]), 20)
	var ids []string
	check(json.Unmarshal([]byte(str(b["workIds"])), &ids) == nil && len(ids) == len(fs))
	result := r.idempotent(imageInput(fs, b), func() string {
		items := []M{}
		for i, f := range fs {
			m := M{"index": i, "workId": ids[i], "outcome": "FAILED", "errorCode": "NOT_FOUND", "coverId": nil}
			items = append(items, m)
			w := r.read("work", ids[i])
			if w == nil {
				continue
			}
			c, code := r.prepareImage(f)
			if code != "" {
				m["errorCode"] = code
				continue
			}
			m["outcome"] = "CREATED"
			if r.read("cover", str(c["coverId"])) != nil {
				m["outcome"] = "REUSED"
			}
			r.publishImage(w, c)
			m["coverId"] = c["coverId"]
			m["errorCode"] = nil
		}
		return encode(M{"items": items})
	})
	return decode(result)
}
func (s *Server) covers(g *gin.RouterGroup) {
	s.mount(g, public, "GET", "/works/:workId/covers", func(r *request) any {
		r.queries("page pageSize")
		w := r.work(r.Param("workId"), false)
		list := []M{}
		for _, id := range stringsOf(w["public"]) {
			info := r.coverInfo(r.get("cover", id))
			if id == w["defaultCoverId"] {
				list = append([]M{info}, list...)
			} else {
				list = append(list, info)
			}
		}
		return merge(r.page(list, "", false), fields(w, "workId defaultCoverId"))
	})
	for prefix, scope := range map[string]int{"/covers": public, "/admin/covers": manager} {
		s.mount(g, scope, "GET", prefix+"/:coverId/image", func(r *request) any {
			r.queries("size")
			id := r.Param("coverId")
			c := r.get("cover", id)
			if !r.admin && c["state"] != "PUBLIC" {
				fail(404, "NOT_FOUND")
			}
			return r.image(id, r.DefaultQuery("size", "STANDARD"), r.admin)
		})
	}
	s.mount(g, member, "POST", "/covers/contributions", contribute)
	a := g.Group("/admin/covers")
	s.mount(a, manager, "GET", "", func(r *request) any {
		r.queries("page pageSize workId state")
		state, id := r.Query("state"), r.Query("workId")
		check(one(state, "", "PUBLIC", "HIDDEN"))
		list := []M{}
		for _, c := range r.all("cover") {
			if state != "" && state != c["state"] || id != "" && !slices.Contains(stringsOf(c["workIds"]), id) {
				continue
			}
			list = append(list, c)
		}
		page := r.page(list, "createdAt", false)
		for i, c := range page["items"].([]M) {
			page["items"].([]M)[i] = r.coverInfo(c)
		}
		return page
	})
	s.mount(a, manager, "POST", "", adminImage)
	s.mount(a, manager, "POST", "/import", importImages)
	s.mount(a, manager, "GET", "/:coverId", func(r *request) any { return r.coverInfo(r.get("cover", r.Param("coverId"))) })
	s.mount(a, manager, "GET", "/:coverId/deletion-preview", func(r *request) any { return r.preview(r.impact(r.get("cover", r.Param("coverId")))) })
	s.mount(a, manager, "PATCH", "/:coverId", setImageState)
	s.mount(a, manager, "DELETE", "/:coverId", setImageState)
	sub := g.Group("/admin/submissions")
	s.mount(sub, manager, "GET", "", submissions)
	s.mount(sub, manager, "GET", "/:submissionId", func(r *request) any { return r.submission(r.get("submission", r.Param("submissionId")), true) })
	s.mount(sub, manager, "GET", "/:submissionId/image", func(r *request) any {
		return r.image(str(r.get("submission", r.Param("submissionId"))["cid"]), "STANDARD", true)
	})
	s.mount(sub, manager, "POST", "/:submissionId/resolve", resolveSubmission)
}
