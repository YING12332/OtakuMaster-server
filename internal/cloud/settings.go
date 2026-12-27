package cloud

import (
	"github.com/gin-gonic/gin"
	"strings"
)

func defaults() M {
	return M{"defaultUserLevel": "NORMAL", "reviewMode": "NONE", "defaultCountLimit": nil, "defaultBytesLimit": nil, "registrationEnabled": true, "maxBackupBytes": 64 << 20, "maxCoverBytes": 1 << 20, "minFreeDiskBytes": 2 << 30, "maxTemporaryBytes": 512 << 20}
}
func (r *request) quota(u M) M {
	q := M{"usedCount": 0, "usedBytes": 0, "maxFileBytes": r.settings["maxBackupBytes"]}
	for name, key := range map[string]string{"Count": "count", "Bytes": "bytes"} {
		v := u["overrides"].(M)[key].(M)
		limit := v["value"]
		if v["mode"] == "INHERIT" {
			limit = r.settings["default"+name+"Limit"]
		}
		q["limit"+name] = limit
	}
	var count, size int64
	must(r.tx.QueryRow("SELECT count(*), coalesce(sum(json_extract(data,'$.sizeBytes')),0) FROM records WHERE kind='backup' AND json_extract(data,'$.uid')=?", u["uid"]).Scan(&count, &size))
	q["usedCount"] = count
	q["usedBytes"] = size
	return q
}
func (r *request) auditEntry(code any) M {
	id := random(16)
	var target any
	if len(r.Params) > 0 && len(r.Params[0].Value) <= 128 {
		target = r.Params[0].Value
	}
	return M{"logId": id, "adminId": r.uid, "action": r.Request.Method + " " + r.FullPath(), "targetId": target, "occurredAt": millis(), "success": code == nil, "errorCode": code}
}
func (s *Server) settingsRoutes(g *gin.RouterGroup) {
	s.mount(g, member, "GET", "/me/backup-quota", func(r *request) any { return r.quota(r.actor) })
	s.mount(g, manager, "PUT", "/admin/users/:uid/quota", func(r *request) any {
		uid := r.Param("uid")
		u := r.get("user", uid)
		m := r.json("count bytes")
		check(len(m) == 2)
		for _, v := range m {
			a, ok := v.(M)
			check(ok && len(a) == 2)
			only(a, "mode value")
			if a["mode"] == "LIMIT" {
				integer(a["value"])
			} else {
				check(one(str(a["mode"]), "INHERIT", "UNLIMITED") && a["value"] == nil)
			}
		}
		u["overrides"] = m
		r.save("user", uid, u)
		return r.managed(u)
	})
	s.mount(g, public, "GET", "/config", func(r *request) any {
		return merge(fields(r.settings, "registrationEnabled maxBackupBytes maxCoverBytes"), M{"coverMime": "image/webp", "coverWidth": 600, "coverHeight": 900, "readFormatVersions": []int{1, 2}, "writeFormatVersion": 2})
	})
	s.mount(g, manager, "GET", "/admin/settings", func(r *request) any { return r.settings })
	s.mount(g, manager, "PATCH", "/admin/settings", func(r *request) any {
		keys := []string{}
		for k := range defaults() {
			keys = append(keys, k)
		}
		p := r.json(strings.Join(keys, " "))
		for k, v := range p {
			switch k {
			case "defaultUserLevel":
				check(one(str(v), "NORMAL", "TRUSTED"))
			case "reviewMode":
				check(one(str(v), "NONE", "ALL", "NORMAL_ONLY"))
			case "registrationEnabled":
				boolean(v)
			case "defaultCountLimit", "defaultBytesLimit":
				if v != nil {
					integer(v)
				}
			case "maxBackupBytes":
				n := integer(v)
				check(n > 0 && n <= 256<<20)
			case "maxCoverBytes":
				n := integer(v)
				check(n > 0 && n <= 5<<20)
			default:
				check(integer(v) >= 256<<20)
			}
		}
		r.save("config", "settings", merge(r.settings, p))
		return r.settings
	})
}
