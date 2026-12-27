package cloud

import (
	"github.com/gin-gonic/gin"
	"slices"
	"sort"
	"strings"
	"time"
)

func stringsOf(value any) []string {
	if a, ok := value.([]string); ok {
		return slices.Clone(a)
	}
	a, _ := value.([]any)
	out := []string{}
	for _, v := range a {
		out = append(out, str(v))
	}
	return out
}
func unique(a []string, more ...string) []string {
	for _, v := range more {
		if !slices.Contains(a, v) {
			a = append(a, v)
		}
	}
	return a
}
func normalize(s string) string { return strings.Join(strings.Fields(fold(s)), "") }
func aliases(v any) []string {
	a, ok := v.([]any)
	check(ok && len(a) <= 100)
	seen := map[string]bool{}
	out := []string{}
	for _, x := range a {
		s := text(x, 120)
		key := normalize(s)
		if !seen[key] {
			out = append(out, s)
			seen[key] = true
		}
	}
	return out
}
func score(w M, q string) int {
	if q == "" {
		return 1
	}
	name := normalize(str(w["name"]))
	if name == q {
		return 3
	}
	partial := strings.Contains(name, q)
	for _, a := range stringsOf(w["aliases"]) {
		alias := normalize(a)
		if alias == q {
			return 2
		}
		partial = partial || strings.Contains(alias, q)
	}
	if partial {
		return 1
	}
	return 0
}
func (r *request) candidates(name string) []string {
	a := []string{}
	q := normalize(name)
	for _, w := range r.all("work") {
		if score(w, q) >= 2 {
			a = append(a, str(w["workId"]))
		}
	}
	return a
}
func (r *request) canonical(id string) string {
	for {
		next := str(r.read("redirect", id)["to"])
		if next == "" {
			return id
		}
		id = next
	}
}
func (r *request) work(id string, write bool) M {
	main := r.canonical(id)
	if write && main != id {
		panic(problem{409, "WORK_MERGED", M{"workId": main}})
	}
	return r.get("work", main)
}
func workInfo(w M) M { return fields(w, "workId name aliases defaultCoverId coverCount updatedAt") }
func (r *request) newWork(name string, names []string) M {
	id := random(16)
	w := M{"workId": id, "name": name, "aliases": names, "public": []string{}, "coverCount": 0, "defaultCoverId": nil, "updatedAt": millis(), "createdAt": millis()}
	r.save("work", id, w)
	return w
}
func (r *request) updateWork(w M) {
	ids := stringsOf(w["public"])
	w["coverCount"] = len(ids)
	if !slices.Contains(ids, str(w["defaultCoverId"])) {
		w["defaultCoverId"] = nil
		if len(ids) > 0 {
			w["defaultCoverId"] = ids[0]
		}
	}
	w["updatedAt"] = max(millis(), num(w["updatedAt"])+1)
	r.save("work", str(w["workId"]), w)
}
func listWorks(r *request) any {
	if r.admin {
		r.queries("q page pageSize hasCover")
	} else {
		r.queries("q page pageSize")
		text(r.Query("q"), 120)
	}
	q := normalize(r.Query("q"))
	has := r.Query("hasCover")
	check(one(has, "", "true", "false"))
	list := []M{}
	for _, w := range r.all("work") {
		if score(w, q) == 0 || has != "" && (has == "true") != (num(w["coverCount"]) > 0) {
			continue
		}
		list = append(list, w)
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := score(list[i], q), score(list[j], q)
		if a != b {
			return a > b
		}
		return num(list[i]["createdAt"]) > num(list[j]["createdAt"])
	})
	for i, w := range list {
		list[i] = workInfo(w)
	}
	return r.page(list, "", false)
}
func resolveWorks(r *request) any {
	a, ok := r.json("items")["items"].([]any)
	check(ok && len(a) > 0 && len(a) <= 100)
	out := []M{}
	for _, item := range a {
		m, ok := item.(M)
		check(ok)
		only(m, "workId coverId")
		id := text(m["workId"], 128)
		w := r.read("work", r.canonical(id))
		v := fields(w, "workId defaultCoverId updatedAt")
		v["requestedWorkId"] = id
		v["selectedCoverValid"] = nil
		v["effectiveCoverId"] = w["defaultCoverId"]
		if supplied, ok := m["coverId"]; ok {
			c := text(supplied, 128)
			valid := slices.Contains(stringsOf(w["public"]), c)
			v["selectedCoverValid"] = valid
			if valid {
				v["effectiveCoverId"] = c
			}
		}
		out = append(out, v)
	}
	return M{"items": out}
}
func (r *request) preview(m M) M {
	t := random(24)
	expiry := time.Now().Add(5 * time.Minute).UnixMilli()
	_, err := r.tx.Exec("DELETE FROM records WHERE kind='preview' AND json_extract(data,'$.until')<=?", millis())
	must(err)
	r.save("preview", hash([]byte(t)), M{"until": expiry, "admin": r.uid, "digest": hash([]byte(encode(m)))})
	delete(m, "revision")
	m["previewToken"] = t
	m["expiresAt"] = expiry
	return m
}
func (r *request) confirm(t string, m M) {
	key := hash([]byte(t))
	p := r.read("preview", key)
	if p["admin"] != r.uid || num(p["until"]) < millis() || p["digest"] != hash([]byte(encode(m))) {
		fail(409, "PREVIEW_STALE")
	}
	r.remove("preview", key)
}
func (r *request) mergeData(b M) (M, M, M) {
	a := r.work(text(b["sourceWorkId"], 128), true)
	w := r.work(text(b["targetWorkId"], 128), true)
	check(a["workId"] != w["workId"])
	ids := stringsOf(w["public"])
	both := []string{}
	for _, id := range stringsOf(a["public"]) {
		if slices.Contains(ids, id) {
			both = append(both, id)
		}
	}
	names := unique(stringsOf(w["aliases"]), str(a["name"]))
	names = unique(names, stringsOf(a["aliases"])...)
	return a, w, M{"source": workInfo(a), "target": workInfo(w), "mergedAliases": names, "commonCoverIds": both, "candidateDefaultIds": unique(ids, stringsOf(a["public"])...)}
}
func mergeWorks(r *request) any {
	m := r.json("sourceWorkId targetWorkId defaultCoverId previewToken")
	check(len(m) == 4)
	id := r.idempotent(m, func() string {
		a, w, info := r.mergeData(m)
		r.confirm(str(m["previewToken"]), info)
		ids := stringsOf(info["candidateDefaultIds"])
		check(len(ids) == 0 && m["defaultCoverId"] == nil || slices.Contains(ids, str(m["defaultCoverId"])))
		from, to := str(a["workId"]), str(w["workId"])
		for _, c := range r.all("cover") {
			refs := stringsOf(c["workIds"])
			if !slices.Contains(refs, from) {
				continue
			}
			c["workIds"] = unique(slices.DeleteFunc(refs, func(id string) bool { return id == from }), to)
			r.save("cover", str(c["coverId"]), c)
		}
		r.remove("work", from)
		r.save("redirect", from, M{"to": to})
		w["defaultCoverId"] = m["defaultCoverId"]
		w["public"] = ids
		w["aliases"] = info["mergedAliases"]
		r.updateWork(w)
		return to
	})
	return workInfo(r.work(id, false))
}
func (s *Server) works(g *gin.RouterGroup) {
	for p, scope := range map[string]int{"/works": public, "/admin/works": manager} {
		s.mount(g, scope, "GET", p, listWorks)
		s.mount(g, scope, "GET", p+"/:workId", func(r *request) any { return workInfo(r.work(r.Param("workId"), false)) })
	}
	s.mount(g, public, "POST", "/works/resolve", resolveWorks)
	a := g.Group("/admin/works")
	s.mount(a, manager, "POST", "", func(r *request) any {
		b := r.json("name aliases allowSameName")
		name := text(b["name"], 120)
		names := []string{}
		if v, ok := b["aliases"]; ok {
			names = aliases(v)
		}
		allow := false
		if v, ok := b["allowSameName"]; ok {
			allow = boolean(v)
		}
		if !allow && len(r.candidates(name)) > 0 {
			fail(409, "NAME_CONFLICT")
		}
		return r.created(workInfo(r.newWork(name, names)))
	})
	s.mount(a, manager, "PATCH", "/:workId", func(r *request) any {
		w := r.work(r.Param("workId"), true)
		b := r.json("name aliases")
		if v, ok := b["name"]; ok {
			w["name"] = text(v, 120)
		}
		if v, ok := b["aliases"]; ok {
			w["aliases"] = aliases(v)
		}
		r.updateWork(w)
		return workInfo(w)
	})
	s.mount(a, manager, "PUT", "/:workId/default-cover", func(r *request) any {
		w := r.work(r.Param("workId"), true)
		id := text(r.json("coverId")["coverId"], 128)
		check(slices.Contains(stringsOf(w["public"]), id))
		w["defaultCoverId"] = id
		r.updateWork(w)
		return workInfo(w)
	})
	s.mount(a, manager, "POST", "/merge-preview", func(r *request) any {
		_, _, info := r.mergeData(r.json("sourceWorkId targetWorkId"))
		return r.preview(info)
	})
	s.mount(a, manager, "POST", "/merge", mergeWorks)
}
