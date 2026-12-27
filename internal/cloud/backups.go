package cloud

import (
	"crypto/rand"
	"github.com/gin-gonic/gin"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

func newShare() string {
	const alphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	var b [16]byte
	_, err := rand.Read(b[:])
	must(err)
	s := "OM"
	for i, v := range b {
		if i%4 == 0 {
			s += "-"
		}
		s += string(alphabet[v&31])
	}
	return s
}
func note(v any) string {
	s, ok := v.(string)
	check(ok && utf8.RuneCountInString(s) <= 500)
	return strings.TrimSpace(s)
}
func (r *request) backupPath(id string) string { return filepath.Join(r.s.root, "backups", id+".zip") }
func (r *request) backup(id string) M {
	b := r.get("backup", id)
	if !r.admin && b["uid"] != r.uid {
		fail(404, "NOT_FOUND")
	}
	return b
}
func (r *request) view(b M) M {
	if r.admin {
		m := fields(b, "cloudBackupId uid backupType formatVersion versionCode backupTime uploadedAt sizeBytes isShared")
		m["username"] = r.get("user", str(b["uid"]))["username"]
		return m
	}
	return fields(b, "cloudBackupId backupId shareId isShared originalFileName backupType formatVersion versionCode backupTime sizeBytes sha256 statistics note")
}
func listBackups(r *request) any {
	allowed := "page pageSize sort isShared backupType"
	uid := r.uid
	order := "TIME_DESC"
	if r.admin {
		allowed += " uid"
		uid = r.Query("uid")
		order = "UPLOAD_DESC"
	}
	r.queries(allowed)
	order = r.DefaultQuery("sort", order)
	check(one(order, "TIME_ASC", "TIME_DESC") || r.admin && one(order, "UPLOAD_DESC", "UPLOAD_ASC"))
	share, kind := r.Query("isShared"), r.Query("backupType")
	check(one(share, "", "true", "false") && one(kind, "", "FULL", "ANIME_LIST"))
	var rows []M
	if uid != "" {
		rows = r.owned("backup", uid)
	} else {
		rows = r.all("backup")
	}
	list := []M{}
	for _, b := range rows {
		if kind != "" && b["backupType"] != kind || share != "" && b["isShared"] != (share == "true") {
			continue
		}
		list = append(list, r.view(b))
	}
	by := "backupTime"
	if strings.HasPrefix(order, "UPLOAD") {
		by = "uploadedAt"
	}
	m := r.page(list, by, strings.HasSuffix(order, "ASC"))
	if !r.admin {
		m["quota"] = r.quota(r.actor)
	}
	return m
}
func createBackup(r *request) any {
	r.limit("backup"+r.uid, 10, time.Minute)
	files, v := r.multipart("file", "note isShared", num(r.settings["maxBackupBytes"]), 1)
	f := files[0]
	if n := num(r.settings["maxBackupBytes"]); f.Size > n {
		tooLarge(n)
	}
	id := r.idempotent([]any{f.Name, f.Digest, v}, func() string {
		if _, ok := v["isShared"]; ok {
			check(one(str(v["isShared"]), "true", "false"))
		}
		msg := ""
		if val, ok := v["note"]; ok {
			msg = note(val)
		}
		existing := r.rows("backup", "AND json_extract(data,'$.uid')=? AND json_extract(data,'$.sha256')=?", r.uid, f.Digest)
		if len(existing) > 0 {
			panic(problem{409, "DUPLICATE_BACKUP", fields(existing[0], "cloudBackupId")})
		}
		q := r.quota(r.actor)
		if q["limitCount"] != nil && num(q["usedCount"]) >= num(q["limitCount"]) {
			panic(problem{409, "QUOTA_COUNT_EXCEEDED", fields(q, "usedCount limitCount")})
		}
		if q["limitBytes"] != nil && num(q["usedBytes"])+f.Size > num(q["limitBytes"]) {
			panic(problem{409, "QUOTA_BYTES_EXCEEDED", merge(fields(q, "usedBytes limitBytes"), M{"incomingBytes": f.Size})})
		}
		m := inspect(f)
		id := random(16)
		r.adopt(f.Path, r.backupPath(id))
		r.save("backup", id, merge(m, M{"uid": r.uid, "cloudBackupId": id, "isShared": v["isShared"] == "true", "note": msg, "shareId": newShare(), "uploadedAt": millis()}))
		r.status = 201
		return id
	})
	return M{"backup": r.view(r.backup(id)), "quota": r.quota(r.actor)}
}
func deleteBackup(r *request) any {
	id := r.Param("cloudBackupId")
	b := r.backup(id)
	r.remove("backup", id)
	r.after = append(r.after, func() { os.Remove(r.backupPath(id)) })
	if r.admin {
		return M{"uid": b["uid"], "quota": r.quota(r.get("user", str(b["uid"])))}
	}
	return r.quota(r.actor)
}
func (r *request) download(b M, shared bool) any {
	name := str(b["originalFileName"])
	if shared {
		name = "OtakuMaster_shared.otaku_backup"
	}
	send := r.file(r.backupPath(str(b["cloudBackupId"])), "application/octet-stream")
	r.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	r.Header("X-Content-SHA256", str(b["sha256"]))
	return send
}
func guest(download bool) endpoint {
	return func(r *request) any {
		r.limit("share"+r.ClientIP(), 30, time.Minute)
		id := strings.ToUpper(strings.TrimSpace(str(r.json("shareId")["shareId"])))
		items := r.rows("backup", "AND json_extract(data,'$.shareId')=?", id)
		if len(items) != 1 || items[0]["isShared"] != true || r.read("user", str(items[0]["uid"]))["status"] != "ACTIVE" {
			fail(404, "SHARE_UNAVAILABLE")
		}
		b := items[0]
		if download {
			return r.download(b, true)
		}
		return merge(fields(b, "backupType formatVersion versionCode backupTime sizeBytes sha256"), fields(b["statistics"].(M), "animeCount seriesCount"))
	}
}
func (s *Server) backups(g *gin.RouterGroup) {
	for path, scope := range map[string]int{"/me/backups": member, "/admin/backups": manager} {
		s.mount(g, scope, "GET", path, listBackups)
		s.mount(g, scope, "GET", path+"/:cloudBackupId", func(r *request) any { return r.view(r.backup(r.Param("cloudBackupId"))) })
		s.mount(g, scope, "DELETE", path+"/:cloudBackupId", deleteBackup)
	}
	s.mount(g, member, "POST", "/me/backups", createBackup)
	p := "/me/backups/:cloudBackupId"
	s.mount(g, member, "PATCH", p, func(r *request) any {
		id := r.Param("cloudBackupId")
		b := r.backup(id)
		m := r.json("note isShared")
		if v, ok := m["note"]; ok {
			b["note"] = note(v)
		}
		if v, ok := m["isShared"]; ok {
			b["isShared"] = boolean(v)
		}
		r.save("backup", id, b)
		return r.view(b)
	})
	s.mount(g, member, "GET", p+"/download", func(r *request) any { return r.download(r.backup(r.Param("cloudBackupId")), false) })
	s.mount(g, member, "POST", p+"/reset-share-id", func(r *request) any {
		id := r.Param("cloudBackupId")
		b := r.backup(id)
		r.idempotent(nil, func() string { b["shareId"] = newShare(); r.save("backup", id, b); return id })
		return r.view(b)
	})
	s.mount(g, public, "POST", "/shares/preview", guest(false))
	s.mount(g, public, "POST", "/shares/download", guest(true))
}
