package cloud

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

var versionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

func apkName(v M) string                       { return "OtakuMaster_" + str(v["latestVersionName"]) + ".apk" }
func (s *Server) releasePath(id string) string { return filepath.Join(s.root, "releases", id+".apk") }
func (r *request) current() M                  { return r.read("release", str(r.read("config", "current")["id"])) }
func releaseInfo(m M) M {
	return fields(m, "releaseId state createdAt publishedAt version packageName fileModifiedAt")
}

func (s *Server) importVersion() error {
	var n int
	if err := s.db.QueryRow("SELECT count(*) FROM records WHERE kind='config' AND id='current'").Scan(&n); err != nil || n > 0 {
		return err
	}
	// The canonical directory already ends in android. Look at the nested
	// legacy copy only during first import, never downgrade to a stale sample.
	var selected M
	for _, name := range []string{"stable.json", "android/stable.json"} {
		p := filepath.Join(s.versionDir, name)
		b, err := os.ReadFile(p)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		var v M
		if err = json.Unmarshal(bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf}), &v); err != nil {
			return err
		}
		if !versionPattern.MatchString(str(v["latestVersionName"])) {
			continue
		}
		if num(v["latestVersionCode"]) > num(selected["latestVersionCode"]) {
			selected = v
		}
	}
	if selected == nil {
		return nil
	}
	selected["downloadUrl"] = releaseURL(selected)
	now := millis()
	m := M{"releaseId": "legacy", "state": "CURRENT", "createdAt": now, "publishedAt": now, "version": selected, "legacy": true}
	_, err := s.db.Exec(`INSERT INTO records VALUES('release','legacy',?),('config','current',?)`, encode(m), encode(M{"id": "legacy"}))
	return err
}

func releaseURL(v M) string {
	return strings.TrimRight(publicOrigin(), "/") + "/download/" + apkName(v)
}
func getVersion(r *request) any {
	if r.DefaultQuery("platform", "android") != "android" || r.DefaultQuery("channel", "stable") != "stable" {
		fail(404, "NOT_FOUND")
	}
	m := r.current()
	if m == nil {
		r.status = 500
		return M{"error": "failed to load version info"}
	}
	v := m["version"].(M)
	// Also correct the URL of legacy records imported by previous builds.
	if m["legacy"] == true {
		v["downloadUrl"] = releaseURL(v)
	}
	current, _ := strconv.ParseInt(r.Query("currentVersionCode"), 10, 64)
	if current > 0 && current < num(v["minSupportedVersionCode"]) {
		v["forceUpdate"] = true
		if str(v["forceUpdateMessage"]) == "" {
			v["forceUpdateMessage"] = "该版本已停止服务，请立即更新"
		}
	}
	r.Header("Cache-Control", "no-cache")
	return v
}
func downloadAPK(r *request) any {
	name := r.Param("file")
	latest := name == "latest"
	if latest {
		current := r.current()
		if current == nil {
			fail(404, "NOT_FOUND")
		}
		name = apkName(current["version"].(M))
	}
	check(filepath.Base(name) == name && !strings.ContainsAny(name, `\/:`) && !strings.Contains(name, "..") && strings.HasSuffix(name, ".apk"))
	path := filepath.Join(r.s.apkDir, name)
	for _, m := range r.all("release") {
		if m["state"] != "DRAFT" && m["legacy"] != true && apkName(m["version"].(M)) == name {
			path = r.s.releasePath(str(m["releaseId"]))
			break
		}
	}
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() {
		fail(404, "NOT_FOUND")
	}
	f, err := os.Open(path)
	if err != nil {
		fail(404, "NOT_FOUND")
	}
	r.cleanup = append(r.cleanup, func() { f.Close() })
	r.Header("Content-Type", "application/vnd.android.package-archive")
	r.Header("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(name, `"`, "")+`"`)
	if latest {
		r.Header("Cache-Control", "no-store, max-age=0")
	} else {
		r.Header("Cache-Control", "public, max-age=31536000, immutable")
	}
	return func() { http.ServeContent(r.Writer, r.Request, name, st.ModTime(), f) }
}
func validAPK(path string) bool {
	z, e := zip.OpenReader(path)
	if e != nil {
		return false
	}
	defer z.Close()
	manifest, dex := false, false
	for _, f := range z.File {
		if f.UncompressedSize64 == 0 {
			continue
		}
		switch f.Name {
		case "AndroidManifest.xml":
			manifest = true
		case "classes.dex":
			dex = true
		}
	}
	return manifest && dex
}
func stageAPK(r *request) any {
	fs, b := r.multipart("file", "versionCode versionName", 256<<20, 1)
	f := fs[0]
	code, e := strconv.ParseInt(str(b["versionCode"]), 10, 32)
	name := text(b["versionName"], 50)
	check(e == nil && code > 0 && versionPattern.MatchString(name))
	id := r.idempotent(imageInput(fs, b), func() string {
		if !validAPK(f.Path) {
			fail(422, "INVALID_APK")
		}
		for _, a := range r.all("release") {
			v := a["version"].(M)
			if v["latestVersionName"] == name || num(v["latestVersionCode"]) == code {
				fail(409, "RELEASE_CONFLICT")
			}
		}
		v := M{"latestVersionName": name, "latestVersionCode": code, "minSupportedVersionCode": code, "minSupportedVersionName": name, "forceUpdate": false, "forceUpdateMessage": "", "releaseNotes": "", "checksumSha256": f.Digest, "apkSizeBytes": f.Size}
		if _, err := os.Stat(filepath.Join(r.s.apkDir, apkName(v))); err == nil {
			fail(409, "RELEASE_CONFLICT")
		}
		if old := r.current(); old != nil {
			merge(v, fields(old["version"].(M), "minSupportedVersionCode minSupportedVersionName forceUpdate forceUpdateMessage"))
		}
		v["downloadUrl"] = releaseURL(v)
		id := random(16)
		r.adopt(f.Path, r.s.releasePath(id))
		r.status = 201
		r.save("release", id, M{"releaseId": id, "state": "DRAFT", "createdAt": millis(), "publishedAt": nil, "version": v})
		return id
	})
	return releaseInfo(r.get("release", id))
}
func publicOrigin() string {
	if v := os.Getenv("OTAKU_PUBLIC_URL"); v != "" {
		return v
	}
	return "https://ying12332.top"
}
func updateRelease(r *request) any {
	id := r.Param("releaseId")
	m := r.get("release", id)
	if m["state"] == "ARCHIVED" {
		fail(409, "STATE_CONFLICT")
	}
	v := m["version"].(M)
	b := r.json("minSupportedVersionCode minSupportedVersionName releaseNotes forceUpdate forceUpdateMessage")
	_, code := b["minSupportedVersionCode"]
	_, name := b["minSupportedVersionName"]
	check(code == name)
	for k, x := range b {
		switch k {
		case "minSupportedVersionCode":
			check(integer(x) >= 1 && num(x) <= num(v["latestVersionCode"]))
		case "minSupportedVersionName":
			check(versionPattern.MatchString(text(x, 50)))
		case "forceUpdate":
			boolean(x)
		default:
			s, ok := x.(string)
			check(ok && utf8.RuneCountInString(s) <= 4000 && (k == "releaseNotes" || utf8.RuneCountInString(s) <= 500))
		}
	}
	merge(v, b)
	r.save("release", id, m)
	return releaseInfo(m)
}
func publish(r *request) any {
	b := r.json("expectedCurrentId")
	id := r.Param("releaseId")
	r.idempotent(b, func() string {
		m := r.get("release", id)
		cur := r.current()
		v := m["version"].(M)
		if m["state"] != "DRAFT" || cur["releaseId"] != b["expectedCurrentId"] {
			fail(409, "STATE_CONFLICT")
		}
		if cur != nil {
			if num(cur["version"].(M)["latestVersionCode"]) >= num(v["latestVersionCode"]) {
				fail(409, "RELEASE_CONFLICT")
			}
			cur["state"] = "ARCHIVED"
			r.save("release", str(cur["releaseId"]), cur)
		}
		if !fileMatches(r.s.releasePath(id), str(v["checksumSha256"])) {
			fail(422, "CHECKSUM_MISMATCH")
		}
		m["state"] = "CURRENT"
		m["publishedAt"] = millis()
		r.save("release", id, m)
		r.save("config", "current", M{"id": id})
		return id
	})
	return releaseInfo(r.get("release", id))
}
func (s *Server) releases(router *gin.Engine, g *gin.RouterGroup) {
	s.mount(g, public, "GET", "/version", getVersion)
	for _, m := range []string{"GET", "HEAD"} {
		s.mount(router, public, m, "/download/:file", downloadAPK)
	}
	a := g.Group("/admin/releases")
	s.mount(a, manager, "GET", "", func(r *request) any {
		r.queries("state page pageSize")
		v := r.Query("state")
		check(one(v, "", "DRAFT", "CURRENT", "ARCHIVED"))
		out := []M{}
		for _, m := range r.all("release") {
			if v == "" || v == m["state"] {
				out = append(out, releaseInfo(m))
			}
		}
		// Imported APKs have no reliable publication date. Keep them below
		// existing records and order old versions by the actual Android code.
		sort.SliceStable(out, func(i, j int) bool {
			a, b := out[i], out[j]
			if a["fileModifiedAt"] != nil && b["fileModifiedAt"] != nil {
				return num(a["version"].(M)["latestVersionCode"]) > num(b["version"].(M)["latestVersionCode"])
			}
			if a["fileModifiedAt"] != nil || b["fileModifiedAt"] != nil {
				return a["fileModifiedAt"] == nil
			}
			return num(a["createdAt"]) > num(b["createdAt"])
		})
		return r.page(out, "", false)
	})
	s.mount(a, manager, "GET", "/current", func(r *request) any {
		m := r.current()
		if m == nil {
			fail(404, "NOT_FOUND")
		}
		return releaseInfo(m)
	})
	s.mount(a, manager, "GET", "/:releaseId", func(r *request) any { return releaseInfo(r.get("release", r.Param("releaseId"))) })
	s.mount(a, manager, "POST", "", stageAPK)
	s.mount(a, manager, "PATCH", "/:releaseId", updateRelease)
	s.mount(a, manager, "POST", "/:releaseId/publish", publish)
	s.mount(a, manager, "DELETE", "/:releaseId", func(r *request) any {
		id := r.Param("releaseId")
		if r.get("release", id)["state"] != "DRAFT" {
			fail(409, "STATE_CONFLICT")
		}
		r.remove("release", id)
		r.after = append(r.after, func() { os.Remove(s.releasePath(id)) })
		return nil
	})
}
