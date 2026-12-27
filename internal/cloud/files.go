package cloud

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type upload struct {
	Path, Name, Mime, Digest string
	Size                     int64
}

func (r *request) diskCheck(extra int64) {
	_, free := diskInfo(r.s.root)
	if free >= 0 && free-extra < num(r.settings["minFreeDiskBytes"]) {
		fail(507, "STORAGE_LOW")
	}
}
func tooLarge(n int64) { panic(problem{413, "FILE_TOO_LARGE", M{"maxBytes": n}}) }

// Don't hold SQLite's single connection while waiting on a slow client.
// Re-read session and policy before the commit, including account revocations.
func (r *request) multipart(field, allowed string, maxSize int64, maxFiles int) ([]upload, M) {
	if r.ContentType() != "multipart/form-data" {
		fail(415, "UNSUPPORTED_MEDIA_TYPE")
	}
	maxTotal := maxSize
	if maxFiles > 1 {
		maxTotal = 20 << 20
	}
	if r.Request.ContentLength > maxTotal+(128<<10) {
		tooLarge(maxTotal)
	}
	r.diskCheck(maxTotal)
	r.s.mu.Lock()
	if r.s.tmpBytes+maxTotal > num(r.settings["maxTemporaryBytes"]) {
		r.s.mu.Unlock()
		r.Header("Retry-After", "5")
		fail(503, "UPLOAD_BUSY")
	}
	r.s.tmpBytes += maxTotal
	r.s.mu.Unlock()
	r.cleanup = append(r.cleanup, func() { r.s.mu.Lock(); r.s.tmpBytes -= maxTotal; r.s.mu.Unlock() })
	must(r.tx.Rollback())
	r.tx = nil
	r.Request.Body = http.MaxBytesReader(r.Writer, r.Request.Body, maxTotal+(128<<10))
	mr, err := r.Request.MultipartReader()
	check(err == nil)
	vals := M{}
	var files []upload
	var total int64
	for {
		part, e := mr.NextPart()
		if e == io.EOF {
			break
		}
		check(e == nil)
		k := part.FormName()
		if k != field {
			check(part.FileName() == "" && one(k, strings.Fields(allowed)...))
			_, exists := vals[k]
			check(!exists)
			b, e := io.ReadAll(io.LimitReader(part, 8193))
			check(e == nil && len(b) <= 8192)
			vals[k] = string(b)
			continue
		}
		check(part.FileName() != "" && len(files) < maxFiles && len(part.FileName()) <= 255)
		tmp, e := os.CreateTemp(filepath.Join(r.s.root, "tmp"), "part-")
		must(e)
		path := tmp.Name()
		r.cleanup = append(r.cleanup, func() { tmp.Close(); os.Remove(path) })
		h := sha256.New()
		size, e := io.Copy(io.MultiWriter(h, tmp), io.LimitReader(part, min(maxSize, maxTotal-total)+1))
		must(tmp.Close())
		total += size
		if size > maxSize {
			tooLarge(maxSize)
		}
		if total > maxTotal {
			tooLarge(maxTotal)
		}
		check(e == nil && size > 0)
		files = append(files, upload{path, part.FileName(), part.Header.Get("Content-Type"), hex.EncodeToString(h.Sum(nil)), size})
	}
	check(len(files) > 0)
	r.begin()
	r.auth()
	r.diskCheck(0)
	return files, vals
}
func (r *request) adopt(src, dest string) {
	must(os.Rename(src, dest))
	committed := false
	r.after = append(r.after, func() { committed = true })
	r.cleanup = append(r.cleanup, func() {
		if !committed {
			os.Remove(dest)
		}
	})
}
func (r *request) file(path, mime string) any {
	f, err := os.Open(path)
	if err != nil {
		fail(404, "NOT_FOUND")
	}
	r.cleanup = append(r.cleanup, func() { f.Close() })
	info, err := f.Stat()
	must(err)
	return func() { r.DataFromReader(200, info.Size(), mime, f, nil) }
}

var uuidRE = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func (r *request) idempotent(payload any, makeResult func() string) string {
	key := r.GetHeader("Idempotency-Key")
	if !uuidRE.MatchString(key) {
		fail(400, "IDEMPOTENCY_KEY_REQUIRED")
	}
	key = hash([]byte(r.uid + "\n" + r.Request.Method + "\n" + r.Request.URL.Path + "\n" + key))
	digest := hash([]byte(encode(payload)))
	if old := r.read("retry", key); num(old["until"]) > millis() {
		if old["digest"] != digest {
			fail(409, "KEY_CONFLICT")
		}
		r.status = int(num(old["status"]))
		return str(old["result"])
	}
	result := makeResult()
	_, err := r.tx.Exec("DELETE FROM records WHERE kind='retry' AND json_extract(data,'$.until')<=?", millis())
	must(err)
	r.save("retry", key, M{"digest": digest, "result": result, "status": r.status, "until": time.Now().Add(24 * time.Hour).UnixMilli()})
	return result
}
