package cloud

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"io"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type problem struct {
	status  int
	code    string
	details M
}

func fail(code int, key string) { panic(problem{code, key, M{}}) }
func check(ok bool) {
	if !ok {
		fail(400, "INVALID_ARGUMENT")
	}
}
func one(value string, choices ...string) bool {
	for _, v := range choices {
		if value == v {
			return true
		}
	}
	return false
}
func text(v any, n int) string {
	s, ok := v.(string)
	s = strings.TrimSpace(s)
	check(ok && s != "" && utf8.RuneCountInString(s) <= n)
	return s
}
func integer(v any) int64 {
	n, ok := v.(float64)
	check(ok && n >= 0 && n <= 9007199254740991 && float64(int64(n)) == n)
	return int64(n)
}
func boolean(v any) bool { b, ok := v.(bool); check(ok); return b }
func only(m M, names string) {
	for k := range m {
		check(one(k, strings.Fields(names)...))
	}
}
func (r *request) json(names string) M {
	if r.ContentType() != "application/json" {
		fail(415, "UNSUPPORTED_MEDIA_TYPE")
	}
	d := json.NewDecoder(http.MaxBytesReader(r.Writer, r.Request.Body, 128<<10))
	tok, err := d.Token()
	check(err == nil && tok == json.Delim('{'))
	m := M{}
	for d.More() {
		tok, err = d.Token()
		check(err == nil)
		k := tok.(string)
		_, ok := m[k]
		check(!ok)
		var v any
		check(d.Decode(&v) == nil)
		m[k] = v
	}
	_, err = d.Token()
	check(err == nil && d.Decode(new(any)) == io.EOF && len(m) > 0)
	only(m, names)
	return m
}
func (r *request) queries(keys string) {
	r.queryChecked = true
	q := r.Request.URL.Query()
	for k, v := range q {
		check(len(v) == 1 && v[0] != "" && one(k, strings.Fields(keys)...))
		if k == "q" {
			text(v[0], 120)
		}
	}
}
func (r *request) page(list []M, sortBy string, asc bool) M {
	p, e := strconv.Atoi(r.DefaultQuery("page", "1"))
	check(e == nil && p >= 1 && p <= 1<<30)
	size, e := strconv.Atoi(r.DefaultQuery("pageSize", "20"))
	check(e == nil && size >= 1 && size <= 100)
	if sortBy != "" {
		sort.SliceStable(list, func(i, j int) bool {
			a, b := num(list[i][sortBy]), num(list[j][sortBy])
			if asc {
				return a < b
			}
			return a > b
		})
	}
	start := min(len(list), (p-1)*size)
	end := min(len(list), start+size)
	return M{"items": list[start:end], "page": p, "pageSize": size, "total": len(list)}
}
func (s *Server) allow(key string, n int, period time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if len(s.limits) > 1024 {
		for k, times := range s.limits {
			if now.Sub(times[len(times)-1]) >= time.Hour {
				delete(s.limits, k)
			}
		}
	}
	a := s.limits[key]
	for len(a) > 0 && now.Sub(a[0]) >= period {
		a = a[1:]
	}
	if len(a) >= n {
		return false
	}
	s.limits[key] = append(a, now)
	return true
}
func (r *request) limit(key string, n int, d time.Duration) {
	if !r.s.allow(key, n, d) {
		r.Header("Retry-After", strconv.Itoa(int(d.Seconds())))
		fail(429, "RATE_LIMITED")
	}
}

type endpoint func(*request) any

const (
	public = iota
	member
	manager
)

func (s *Server) mount(g gin.IRoutes, scope int, method, path string, f endpoint) {
	g.Handle(method, path, func(c *gin.Context) {
		r := &request{Context: c, s: s, status: 200, admin: scope == manager}
		rid := random(12)
		c.Header("X-Request-Id", rid)
		c.Header("Cache-Control", "no-store")
		defer s.runtime.request(r, time.Now(), rid)
		defer func() {
			recovered := recover()
			if r.tx != nil {
				_ = r.tx.Rollback()
			}
			for _, fn := range r.cleanup {
				fn()
			}
			if recovered == nil {
				return
			}
			p, ok := recovered.(problem)
			if !ok {
				log.Printf("cloud error request=%s route=%s type=%T", rid, c.FullPath(), recovered)
				p = problem{500, "INTERNAL_ERROR", M{}}
			}
			// A failed mutation's transaction has already been rolled back.
			r.errorCode = p.code
			if r.admin && r.actor != nil && method != "GET" {
				entry := r.auditEntry(p.code)
				if _, err := s.db.Exec("INSERT INTO records VALUES('audit',?,?)", entry["logId"], encode(entry)); err != nil {
					log.Printf("audit write failed request=%s", rid)
				}
			}
			if !c.Writer.Written() {
				c.JSON(p.status, M{"code": p.code, "message": http.StatusText(p.status), "requestId": rid, "fields": M{}, "details": p.details})
			}
		}()
		if c.Request.Method != "GET" && c.Request.URL.RawQuery != "" {
			fail(400, "INVALID_ARGUMENT")
		}
		r.begin()
		if scope != public {
			r.auth()
		}
		out := f(r)
		if !r.queryChecked && c.Request.URL.RawQuery != "" && c.FullPath() != "/api/v1/version" && c.FullPath() != "/download/:file" {
			fail(400, "INVALID_ARGUMENT")
		}
		if r.admin && r.uid != "" && method != "GET" {
			entry := r.auditEntry(nil)
			r.save("audit", str(entry["logId"]), entry)
		}
		must(r.tx.Commit())
		r.tx = nil
		for _, fn := range r.after {
			fn()
		}
		if c.Writer.Written() {
			return
		}
		if send, ok := out.(func()); ok {
			send()
			return
		}
		if out == nil {
			c.Status(204)
			return
		}
		c.JSON(r.status, out)
	})
}
func (r *request) begin() {
	tx, e := r.s.db.BeginTx(r.Request.Context(), nil)
	must(e)
	r.tx = tx
	r.settings = defaults()
	merge(r.settings, r.read("config", "settings"))
}
func (s *Server) Register(router *gin.Engine) {
	g := router.Group("/api/v1")
	s.accounts(g)
	s.backups(g)
	s.works(g)
	s.covers(g)
	s.releases(router, g)
	s.ops(g)
	registerAdmin(router)
}
