package cloud

import (
	"crypto/pbkdf2"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"github.com/gin-gonic/gin"
	"golang.org/x/text/unicode/norm"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var usernamePattern = regexp.MustCompile(`^[\pL\pN_-]{3,32}$`)

func fold(s string) string        { return strings.ToLower(norm.NFKC.String(strings.TrimSpace(s))) }
func validPassword(p string) bool { n := utf8.RuneCountInString(p); return n >= 8 && n <= 128 }
func derive(p, salt string) string {
	key, err := pbkdf2.Key(sha256.New, p, []byte(salt), 600000, 32)
	must(err)
	return hex.EncodeToString(key)
}
func passwordHash(p string) string { salt := random(16); return salt + ":" + derive(p, salt) }
func matches(user M, p string) bool {
	salt, key, _ := strings.Cut(str(user["hash"]), ":")
	got := derive(p, salt)
	return subtle.ConstantTimeCompare([]byte(got), []byte(key)) == 1
}
func profile(u M) M {
	return fields(u, "uid username level canContribute mustChangePassword createdAt avatarVersion")
}

const adminLifetime = 8 * time.Hour
const adminCookie = "__Host-otaku-admin"

// Browser sessions require an explicit same-origin fetch. Bearer clients
// and ordinary app accounts never use ambient browser credentials.
func (r *request) browserAdmin() bool {
	if r.GetHeader("X-Otaku-Admin") != "1" || r.GetHeader("Authorization") != "" {
		return false
	}
	if !one(r.GetHeader("Sec-Fetch-Site"), "", "same-origin") || http.NewCrossOriginProtection().Check(r.Request) != nil {
		fail(403, "FORBIDDEN")
	}
	return true
}

func (r *request) setAdminCookie(value string, expiry int64) {
	c := &http.Cookie{Name: adminCookie, Value: value, Path: "/", HttpOnly: true,
		Secure: true, SameSite: http.SameSiteStrictMode, MaxAge: int(adminLifetime.Seconds()), Expires: time.UnixMilli(expiry)}
	if value == "" {
		c.MaxAge = -1
	}
	r.after = append(r.after, func() { http.SetCookie(r.Writer, c) })
}

func (r *request) auth() {
	value, ok := strings.CutPrefix(r.GetHeader("Authorization"), "Bearer ")
	browser := r.admin && r.browserAdmin()
	if browser {
		value, _ = r.Cookie(adminCookie)
	} else if !ok {
		fail(401, "SESSION_EXPIRED")
	}
	if value == "" {
		fail(401, "SESSION_EXPIRED")
	}
	r.token = hash([]byte(value))
	session := r.read("session", r.token)
	if num(session["expiresAt"]) <= millis() || (session["browser"] == true) != browser {
		fail(401, "SESSION_EXPIRED")
	}
	if session["admin"] != r.admin {
		fail(403, "FORBIDDEN")
	}
	r.uid = str(session["uid"])
	kind := "user"
	if r.admin {
		kind = "admin"
	}
	r.actor = r.get(kind, r.uid)
	if !r.admin && r.actor["status"] != "ACTIVE" {
		fail(401, "SESSION_EXPIRED")
	}
	if r.actor["mustChangePassword"] == true && !one(r.FullPath(), "/api/v1/me", "/api/v1/me/password", "/api/v1/auth/logout") {
		fail(403, "PASSWORD_CHANGE_REQUIRED")
	}
}
func (r *request) revoke(uid string) {
	_, err := r.tx.Exec("DELETE FROM records WHERE kind='session' AND json_extract(data,'$.uid')=?", uid)
	must(err)
}
func register(r *request) any {
	r.limit("register"+r.ClientIP(), 10, time.Hour)
	if r.settings["registrationEnabled"] != true {
		fail(403, "REGISTRATION_CLOSED")
	}
	b := r.json("username password")
	name := text(b["username"], 32)
	pass := str(b["password"])
	key := fold(name)
	check(usernamePattern.MatchString(key) && validPassword(pass))
	if r.read("username", key) != nil {
		fail(409, "USERNAME_TAKEN")
	}
	uid := random(16)
	inherit := M{"mode": "INHERIT", "value": nil}
	u := M{"uid": uid, "key": key, "username": name, "hash": passwordHash(pass), "status": "ACTIVE", "level": r.settings["defaultUserLevel"], "createdAt": millis(), "canContribute": true, "mustChangePassword": false, "overrides": M{"count": inherit, "bytes": inherit}}
	r.save("username", key, M{"uid": uid})
	r.save("user", uid, u)
	return r.created(profile(u))
}
func login(admin bool) endpoint {
	return func(r *request) any {
		browser := admin && r.browserAdmin()
		b := r.json("username password")
		key := fold(text(b["username"], 32))
		pass := str(b["password"])
		check(pass != "" && len(pass) <= 512)
		ip := r.ClientIP()
		r.limit("login"+ip+key, 10, 10*time.Minute)
		var u M
		uid := "admin"
		life := adminLifetime
		if admin {
			u = r.read("admin", "admin")
			if fold(str(u["username"])) != key {
				u = nil
			}
		} else {
			uid = str(r.read("username", key)["uid"])
			u = r.read("user", uid)
			life = 30 * 24 * time.Hour
		}
		if !matches(u, pass) || u["mustChangePassword"] == true && num(u["tempExpires"]) <= millis() {
			fail(401, "INVALID_CREDENTIALS")
		}
		r.s.mu.Lock()
		delete(r.s.limits, "login"+ip+key)
		r.s.mu.Unlock()
		if !admin && u["status"] != "ACTIVE" {
			fail(403, "ACCOUNT_"+str(u["status"]))
		}
		token := random(32)
		expiry := time.Now().Add(life).UnixMilli()
		if u["mustChangePassword"] == true {
			expiry = min(expiry, num(u["tempExpires"]))
		}
		_, err := r.tx.Exec("DELETE FROM records WHERE kind='session' AND json_extract(data,'$.expiresAt')<=?", millis())
		must(err)
		r.save("session", hash([]byte(token)), M{"uid": uid, "admin": admin, "expiresAt": expiry, "browser": browser})
		if browser {
			if old, err := r.Cookie(adminCookie); err == nil {
				if key := hash([]byte(old)); r.read("session", key)["browser"] == true {
					r.remove("session", key)
				}
			}
			r.setAdminCookie(token, expiry)
			return M{"admin": fields(u, "adminId username"), "expiresAt": expiry, "serverTime": millis()}
		}
		m := M{"accessToken": token, "expiresAt": expiry}
		if admin {
			m["admin"] = fields(u, "adminId username")
		} else {
			m["user"] = profile(u)
		}
		return m
	}
}
func password(r *request) any {
	m := r.json("currentPassword newPassword")
	p := str(m["newPassword"])
	check(validPassword(p) && p != m["currentPassword"])
	if !matches(r.actor, str(m["currentPassword"])) {
		fail(401, "INVALID_CREDENTIALS")
	}
	r.actor["hash"] = passwordHash(p)
	kind := "admin"
	if !r.admin {
		kind = "user"
		r.actor["mustChangePassword"] = false
		delete(r.actor, "tempExpires")
	}
	r.save(kind, r.uid, r.actor)
	r.revoke(r.uid)
	if r.admin && r.browserAdmin() {
		r.setAdminCookie("", 0)
	}
	return nil
}
func (r *request) setStatus(u M, from, to string) {
	if u["status"] != from {
		fail(409, "STATE_CONFLICT")
	}
	uid := str(u["uid"])
	u["status"] = to
	if to != "ACTIVE" {
		r.revoke(uid)
		for _, b := range r.owned("backup", uid) {
			b["isShared"] = false
			r.save("backup", str(b["cloudBackupId"]), b)
		}
	}
	if to == "DEACTIVATED" {
		u["deactivatedAt"] = millis()
	} else {
		delete(u, "deactivatedAt")
	}
	r.save("user", uid, u)
}
func (r *request) managed(u M) M {
	return merge(profile(u), M{"status": u["status"], "deactivatedAt": u["deactivatedAt"], "overrides": u["overrides"], "quota": r.quota(u)})
}
func userList(r *request) any {
	r.queries("page pageSize q level canContribute status")
	q := fold(r.Query("q"))
	list := []M{}
	check(one(r.Query("level"), "", "NORMAL", "TRUSTED") && one(r.Query("status"), "", "ACTIVE", "DEACTIVATED", "DISABLED") && one(r.Query("canContribute"), "", "true", "false"))
	for _, u := range r.all("user") {
		if q != "" && !strings.Contains(str(u["key"]), q) && !strings.Contains(str(u["uid"]), q) {
			continue
		}
		if v := r.Query("level"); v != "" && v != u["level"] {
			continue
		}
		if v := r.Query("status"); v != "" && v != u["status"] {
			continue
		}
		if v := r.Query("canContribute"); v != "" && (v == "true") != u["canContribute"] {
			continue
		}
		list = append(list, r.managed(u))
	}
	return r.page(list, "createdAt", false)
}
func (s *Server) accounts(g *gin.RouterGroup) {
	pub := func(path string, f endpoint) { s.mount(g, public, "POST", path, f) }
	pub("/auth/register", register)
	pub("/auth/login", login(false))
	pub("/admin/auth/login", login(true))
	for prefix, scope := range map[string]int{"": member, "/admin": manager} {
		s.mount(g, scope, "POST", prefix+"/auth/logout", func(r *request) any {
			r.remove("session", r.token)
			if r.admin && r.browserAdmin() {
				r.setAdminCookie("", 0)
			}
			return nil
		})
		s.mount(g, scope, "PUT", prefix+"/me/password", password)
		s.mount(g, scope, "GET", prefix+"/me", func(r *request) any {
			if r.admin {
				me := fields(r.actor, "adminId username")
				if r.browserAdmin() {
					me["expiresAt"] = r.get("session", r.token)["expiresAt"]
					me["serverTime"] = millis()
				}
				return me
			}
			return profile(r.actor)
		})
	}
	s.mount(g, member, "GET", "/me/avatar", getAvatar)
	s.mount(g, member, "PUT", "/me/avatar", putAvatar)
	s.mount(g, member, "DELETE", "/me/avatar", deleteAvatar)
	s.mount(g, member, "POST", "/me/deactivate", func(r *request) any {
		if !matches(r.actor, str(r.json("password")["password"])) {
			fail(401, "INVALID_CREDENTIALS")
		}
		r.setStatus(r.actor, "ACTIVE", "DEACTIVATED")
		return nil
	})
	a := g.Group("/admin/users")
	s.mount(a, manager, "GET", "", userList)
	s.mount(a, manager, "GET", "/:uid", func(r *request) any { return r.managed(r.get("user", r.Param("uid"))) })
	s.mount(a, manager, "PATCH", "/:uid", func(r *request) any {
		uid := r.Param("uid")
		u := r.get("user", uid)
		p := r.json("level canContribute")
		for k, v := range p {
			if k == "level" {
				check(one(str(v), "NORMAL", "TRUSTED"))
			} else {
				boolean(v)
			}
		}
		r.save("user", uid, merge(u, p))
		return r.managed(u)
	})
	for action, states := range map[string][2]string{"disable": {"ACTIVE", "DISABLED"}, "enable": {"DISABLED", "ACTIVE"}, "restore": {"DEACTIVATED", "ACTIVE"}} {
		s.mount(a, manager, "POST", "/:uid/"+action, func(r *request) any {
			u := r.get("user", r.Param("uid"))
			r.setStatus(u, states[0], states[1])
			return r.managed(u)
		})
	}
	s.mount(a, manager, "POST", "/:uid/reset-password", func(r *request) any {
		uid := r.Param("uid")
		u := r.get("user", uid)
		if u["status"] != "ACTIVE" {
			fail(409, "STATE_CONFLICT")
		}
		pass := random(10)
		expiry := time.Now().Add(24 * time.Hour).UnixMilli()
		u["hash"] = passwordHash(pass)
		u["mustChangePassword"] = true
		u["tempExpires"] = expiry
		r.save("user", uid, u)
		r.revoke(uid)
		return M{"temporaryPassword": pass, "expiresAt": expiry}
	})
	s.settingsRoutes(g)
}
