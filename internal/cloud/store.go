// Package cloud implements the single-instance OtakuMaster cloud API.
// SQLite stores small JSON records. Uploaded files never enter the database.
package cloud

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	_ "github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type M = map[string]any
type Server struct {
	runtime                  serviceLog
	tmpBytes                 int64
	db                       *sql.DB
	root, apkDir, versionDir string
	mu                       sync.Mutex
	limits                   map[string][]time.Time
}

func Open(root, apkDir, versionDir string) (*Server, error) {
	s := &Server{root: root, apkDir: apkDir, versionDir: versionDir, limits: map[string][]time.Time{}}
	for _, sub := range []string{"backups", "tmp", "covers", "releases"} {
		if err := os.MkdirAll(filepath.Join(root, sub), 0700); err != nil {
			return nil, err
		}
	}
	db, err := sql.Open("sqlite3", filepath.Join(root, "cloud.db"))
	if err != nil {
		return nil, err
	}
	s.db = db
	// One connection serializes quota checks and mutations, including retries.
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(`PRAGMA secure_delete=ON;
 CREATE TABLE IF NOT EXISTS records (
 kind TEXT NOT NULL, id TEXT NOT NULL, data TEXT NOT NULL CHECK(json_valid(data)),
 PRIMARY KEY(kind,id)) WITHOUT ROWID;
 CREATE TABLE IF NOT EXISTS avatars (uid TEXT PRIMARY KEY, image BLOB NOT NULL) WITHOUT ROWID;
 CREATE INDEX IF NOT EXISTS owner ON records(kind,json_extract(data,'$.uid'));
 CREATE UNIQUE INDEX IF NOT EXISTS names ON records(json_extract(data,'$.key')) WHERE kind='user';
 CREATE UNIQUE INDEX IF NOT EXISTS shares ON records(json_extract(data,'$.shareId')) WHERE kind='backup';`); err != nil {
		db.Close()
		return nil, err
	}
	if pass := os.Getenv("OTAKU_ADMIN_PASSWORD"); pass != "" {
		user := os.Getenv("OTAKU_ADMIN_USERNAME")
		if user == "" {
			user = "admin"
		}
		if !validPassword(pass) {
			db.Close()
			return nil, errors.New("OTAKU_ADMIN_PASSWORD must contain 8 to 128 characters")
		}
		_, err = db.Exec("INSERT OR IGNORE INTO records VALUES('admin','admin',?)", encode(M{"adminId": "admin", "username": user, "hash": passwordHash(pass)}))
		if err != nil {
			db.Close()
			return nil, err
		}
	}
	if _, err = db.Exec(`UPDATE records SET data=json_set(data,'$.state','FAILED','$.errorCode','INTERRUPTED','$.finishedAt',?) WHERE kind='job' AND data->>'state' IN ('RUNNING','QUEUED')`, millis()); err != nil {
		db.Close()
		return nil, err
	}
	if err = s.importVersion(); err != nil {
		db.Close()
		return nil, err
	}
	s.runtime.open(root)
	if err = s.importHistory(historicalCatalog); err != nil {
		db.Close()
		return nil, err
	}
	s.runtime.event("INFO", "服务初始化完成")
	return s, nil
}
func (s *Server) Close() error { return s.db.Close() }
func millis() int64            { return time.Now().UnixMilli() }
func random(n int) string {
	b := make([]byte, n)
	_, err := rand.Read(b)
	must(err)
	return hex.EncodeToString(b)
}
func hash(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func must(err error) {
	if err != nil {
		panic(err)
	}
}
func encode(v any) string { b, err := json.Marshal(v); must(err); return string(b) }
func decode(v string) M   { var m M; must(json.Unmarshal([]byte(v), &m)); return m }
func str(v any) string    { s, _ := v.(string); return s }
func num(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int:
		return int64(n)
	case int64:
		return n
	}
	return 0
}
func fields(m M, names string) M {
	out := M{}
	for _, k := range strings.Fields(names) {
		out[k] = m[k]
	}
	return out
}
func merge(m M, vals M) M {
	for k, v := range vals {
		m[k] = v
	}
	return m
}

type request struct {
	errorCode    string
	queryChecked bool
	*gin.Context
	s               *Server
	tx              *sql.Tx
	actor, settings M
	uid, token      string
	admin           bool
	status          int
	cleanup, after  []func()
}

func (r *request) read(kind, id string) M {
	var data string
	err := r.tx.QueryRow("SELECT data FROM records WHERE kind=? AND id=?", kind, id).Scan(&data)
	if err == sql.ErrNoRows {
		return nil
	}
	must(err)
	return decode(data)
}
func (r *request) get(kind, id string) M {
	v := r.read(kind, id)
	if v == nil {
		fail(404, "NOT_FOUND")
	}
	return v
}
func (r *request) rows(kind string, filter string, args ...any) []M {
	rows, err := r.tx.Query("SELECT data FROM records WHERE kind=? "+filter, append([]any{kind}, args...)...)
	must(err)
	defer rows.Close()
	list := []M{}
	for rows.Next() {
		var data string
		must(rows.Scan(&data))
		list = append(list, decode(data))
	}
	must(rows.Err())
	return list
}
func (r *request) all(kind string) []M { return r.rows(kind, "") }
func (r *request) owned(kind, uid string) []M {
	return r.rows(kind, "AND json_extract(data,'$.uid')=?", uid)
}
func (r *request) save(kind, id string, m M) {
	_, err := r.tx.Exec("INSERT INTO records VALUES(?,?,?) ON CONFLICT(kind,id) DO UPDATE SET data=excluded.data", kind, id, encode(m))
	must(err)
}
func (r *request) remove(kind, id string) {
	_, err := r.tx.Exec("DELETE FROM records WHERE kind=? AND id=?", kind, id)
	must(err)
}
func (r *request) created(v any) any { r.status = 201; return v }
