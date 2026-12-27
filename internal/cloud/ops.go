package cloud

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"github.com/gin-gonic/gin"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func fileMatches(path, digest string) bool {
	f, e := os.Open(path)
	if e != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	_, e = io.Copy(h, f)
	return e == nil && hex.EncodeToString(h.Sum(nil)) == digest
}
func dashboard(r *request) any {
	total, free := diskInfo(r.s.root)
	m := M{"sampledAt": millis(), "diskTotalBytes": nil, "diskFreeBytes": nil, "memoryTotalBytes": nil, "memoryAvailableBytes": nil}
	if total >= 0 {
		m["diskTotalBytes"] = total
		m["diskFreeBytes"] = free
	}
	if info, e := os.ReadFile("/proc/meminfo"); e == nil {
		for _, line := range strings.Split(string(info), "\n") {
			parts := strings.Fields(line)
			if len(parts) < 2 {
				continue
			}
			k := map[string]string{"MemTotal:": "memoryTotalBytes", "MemAvailable:": "memoryAvailableBytes"}[parts[0]]
			if k != "" {
				n, _ := strconv.ParseInt(parts[1], 10, 64)
				m[k] = n * 1024
			}
		}
	}
	for key, filter := range map[string]string{
		"activeUsers": "kind='user' AND data->>'status'='ACTIVE'", "disabledUsers": "kind='user' AND data->>'status'='DISABLED'", "deactivatedUsers": "kind='user' AND data->>'status'='DEACTIVATED'",
		"backupCount": "kind='backup'", "sharedCount": "kind='backup' AND data->>'isShared'=1", "workCount": "kind='work'", "publicCoverCount": "kind='cover' AND data->>'state'='PUBLIC'",
		"pendingReviewCount": "kind='submission' AND data->>'needsReview'=1", "pendingMatchCount": "kind='submission' AND data->>'needsMatch'=1"} {
		var n int64
		must(r.tx.QueryRow("SELECT count(*) FROM records WHERE " + filter).Scan(&n))
		m[key] = n
	}
	var backup, cover int64
	must(r.tx.QueryRow("SELECT coalesce(sum(data->>'sizeBytes'),0) FROM records WHERE kind='backup'").Scan(&backup))
	must(r.tx.QueryRow("SELECT coalesce(sum(data->>'totalBytes'),0) FROM records WHERE kind IN ('cover','pendingImage')").Scan(&cover))
	m["backupBytes"] = backup
	m["coverBytes"] = cover
	return m
}
func auditList(r *request) any {
	r.queries("page pageSize adminId action from to success")
	since, e := strconv.ParseInt(r.DefaultQuery("from", "0"), 10, 64)
	check(e == nil && since >= 0)
	until, e := strconv.ParseInt(r.DefaultQuery("to", "9007199254740991"), 10, 64)
	check(e == nil && until > since)
	a := []M{}
	for _, m := range r.all("audit") {
		if v := r.Query("adminId"); v != "" && m["adminId"] != v {
			continue
		}
		if v := r.Query("action"); v != "" && m["action"] != v {
			continue
		}
		if r.boolMatch(m, "success") && num(m["occurredAt"]) >= since && num(m["occurredAt"]) < until {
			a = append(a, m)
		}
	}
	return r.page(a, "occurredAt", false)
}
func (r *request) inventory() map[string]string {
	files := map[string]string{}
	for _, b := range r.all("backup") {
		files[r.backupPath(str(b["cloudBackupId"]))] = str(b["sha256"])
	}
	for _, rel := range r.all("release") {
		v := rel["version"].(M)
		path := r.s.releasePath(str(rel["releaseId"]))
		if rel["legacy"] == true {
			path = filepath.Join(r.s.apkDir, apkName(v))
		}
		files[path] = str(v["checksumSha256"])
	}
	for _, kind := range []string{"cover", "pendingImage"} {
		for _, c := range r.all(kind) {
			for size := range widths {
				path := r.imagePath(str(c["coverId"]), size)
				files[path] = str(c["hash"+size])
			}
		}
	}
	return files
}
func (r *request) verify() M {
	files := r.inventory()
	missing, corrupt, orphaned := 0, 0, 0
	for p, digest := range files {
		if st, e := os.Lstat(p); e != nil {
			missing++
		} else if !st.Mode().IsRegular() || !fileMatches(p, digest) {
			corrupt++
		}
	}
	for _, dir := range []string{"covers", "backups", "releases"} {
		base := filepath.Join(r.s.root, dir)
		list, e := os.ReadDir(base)
		must(e)
		for _, f := range list {
			if _, ok := files[filepath.Join(base, f.Name())]; !ok {
				orphaned++
			}
		}
	}
	return M{"checked": len(files), "missing": missing, "corrupt": corrupt, "orphaned": orphaned}
}
func addFile(z *zip.Writer, p, name string) {
	in, e := os.Open(p)
	must(e)
	defer in.Close()
	out, e := z.CreateHeader(&zip.FileHeader{Name: filepath.ToSlash(name), Method: zip.Store})
	must(e)
	_, e = io.Copy(out, in)
	must(e)
}

// Snapshot under the single SQLite connection with a read transaction.
// Store files without recompressing APK, WebP or ZIP on a small host.
func (r *request) snapshot(dir string) M {
	id := random(16)
	f, e := os.CreateTemp(dir, ".snapshot-")
	must(e)
	defer func() { f.Close(); os.Remove(f.Name()) }()
	z := zip.NewWriter(f)
	addFile(z, filepath.Join(r.s.root, "cloud.db"), "cloud/cloud.db")
	for _, src := range []struct{ dir, name string }{{filepath.Join(r.s.root, "covers"), "cloud/covers"}, {filepath.Join(r.s.root, "releases"), "cloud/releases"}, {filepath.Join(r.s.root, "backups"), "cloud/backups"}, {r.s.apkDir, "apks"}} {
		entries, e := os.ReadDir(src.dir)
		if os.IsNotExist(e) {
			continue
		}
		must(e)
		for _, entry := range entries {
			if !entry.Type().IsRegular() || src.name == "apks" && !strings.HasSuffix(entry.Name(), ".apk") {
				continue
			}
			addFile(z, filepath.Join(src.dir, entry.Name()), src.name+"/"+entry.Name())
		}
	}
	must(z.Close())
	must(f.Sync())
	info, e := f.Stat()
	must(e)
	must(f.Close())
	must(os.Rename(f.Name(), filepath.Join(dir, id+".zip")))
	return M{"snapshotId": id, "sizeBytes": info.Size()}
}
func (s *Server) runJob(j M, dir string) {
	id := str(j["jobId"])
	update := func() { _, _ = s.db.Exec("UPDATE records SET data=? WHERE kind='job' AND id=?", encode(j), id) }
	defer func() {
		if recover() != nil {
			j["state"] = "FAILED"
			j["errorCode"] = "INTERNAL_ERROR"
		}
		j["finishedAt"] = millis()
		update()
		level := "INFO"
		if j["state"] == "FAILED" {
			level = "ERROR"
		}
		s.runtime.event(level, str(j["type"])+" "+str(j["state"]))
	}()
	j["state"] = "RUNNING"
	j["startedAt"] = millis()
	update()
	tx, e := s.db.Begin()
	must(e)
	defer tx.Rollback()
	r := &request{s: s, tx: tx}
	_ = r.read("job", id)
	if j["type"] == "BACKUP" {
		j["result"] = r.snapshot(dir)
	} else {
		j["result"] = r.verify()
	}
	j["state"] = "SUCCEEDED"
}
func startJob(r *request) any {
	b := r.json("type")
	typ := str(b["type"])
	check(one(typ, "BACKUP", "VERIFY_FILES"))
	id := r.idempotent(b, func() string {
		dir := os.Getenv("OTAKU_SNAPSHOT_DIR")
		if typ == "BACKUP" {
			if st, e := os.Stat(dir); e != nil || !st.IsDir() || !filepath.IsAbs(dir) {
				fail(503, "BACKUP_TARGET_UNAVAILABLE")
			}
		}
		for _, j := range r.all("job") {
			if one(str(j["state"]), "QUEUED", "RUNNING") {
				fail(409, "JOB_BUSY")
			}
		}
		id := random(16)
		j := M{"jobId": id, "type": typ, "state": "QUEUED", "createdAt": millis(), "startedAt": nil, "finishedAt": nil, "result": nil, "errorCode": nil}
		r.save("job", id, j)
		s := r.s
		r.after = append(r.after, func() { go s.runJob(j, dir) })
		r.status = 202
		return id
	})
	return r.get("job", id)
}
func (s *Server) ops(g *gin.RouterGroup) {
	a := g.Group("/admin")
	s.mount(a, manager, "GET", "/dashboard", dashboard)
	s.mount(a, manager, "GET", "/audit-logs", auditList)
	s.mount(a, manager, "GET", "/runtime-logs", runtimeLogs)
	s.mount(a, manager, "POST", "/jobs", startJob)
	s.mount(a, manager, "GET", "/jobs/:jobId", func(r *request) any { return r.get("job", r.Param("jobId")) })
	s.mount(a, manager, "GET", "/jobs", func(r *request) any {
		r.queries("page pageSize state type")
		out := []M{}
		for _, m := range r.all("job") {
			if v := r.Query("type"); v != "" && m["type"] != v {
				continue
			}
			if v := r.Query("state"); v != "" && m["state"] != v {
				continue
			}
			out = append(out, m)
		}
		return r.page(out, "createdAt", false)
	})
}
