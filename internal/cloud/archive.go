package cloud

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"strings"
)

func validArchive(ok bool) {
	if !ok {
		fail(422, "INVALID_ARCHIVE")
	}
}
func manifestOK(ok bool) {
	if !ok {
		fail(422, "INVALID_MANIFEST")
	}
}
func whole(v any) bool {
	n, ok := v.(float64)
	return ok && n >= 0 && n <= 9007199254740991 && float64(int64(n)) == n
}
func inspect(f upload) M {
	if !strings.HasSuffix(strings.ToLower(f.Name), ".otaku_backup") || !one(f.Mime, "application/octet-stream", "application/zip") {
		fail(415, "UNSUPPORTED_MEDIA_TYPE")
	}
	z, err := zip.OpenReader(f.Path)
	validArchive(err == nil)
	defer z.Close()
	var meta, db *zip.File
	dir := false
	for _, entry := range z.File {
		validArchive(entry.Flags&1 == 0)
		if entry.Name == "db/" {
			validArchive(!dir && entry.UncompressedSize64 == 0)
			dir = true
			continue
		}
		validArchive(entry.Mode().IsRegular())
		switch entry.Name {
		case "manifest.json":
			validArchive(meta == nil)
			meta = entry
		case "db/otaku_master.db":
			validArchive(db == nil)
			db = entry
		default:
			fail(422, "INVALID_ARCHIVE")
		}
	}
	validArchive(meta != nil && db != nil)
	if meta.UncompressedSize64 > 256<<10 {
		tooLarge(256 << 10)
	}
	if db.UncompressedSize64 > 256<<20 {
		tooLarge(256 << 20)
	}
	mr, e := meta.Open()
	validArchive(e == nil)
	defer mr.Close()
	b, e := io.ReadAll(io.LimitReader(mr, (256<<10)+1))
	validArchive(e == nil && len(b) <= 256<<10)
	var m M
	manifestOK(json.Unmarshal(b, &m) == nil)
	v := m["formatVersion"]
	kind, exists := m["backupType"]
	switch v {
	case float64(1):
		if !exists {
			kind = "FULL"
		}
		if kind != "FULL" {
			fail(422, "INVALID_BACKUP_TYPE")
		}
	case float64(2):
		if !one(str(kind), "FULL", "ANIME_LIST") {
			fail(422, "INVALID_BACKUP_TYPE")
		}
	default:
		fail(422, "UNSUPPORTED_FORMAT_VERSION")
	}
	date, _ := m["createdAt"].(M)
	app, _ := m["app"].(M)
	stats, _ := m["statistics"].(M)
	base, _ := m["database"].(M)
	manifestOK(uuidRE.MatchString(str(m["backupId"])) && whole(date["timestamp"]) && num(date["timestamp"]) > 0 && str(date["formatted"]) != "")
	manifestOK(whole(app["versionCode"]) && num(app["versionCode"]) > 0 && str(app["packageName"]) != "" && str(app["versionName"]) != "")
	manifestOK(str(base["name"]) != "" && whole(base["sqliteUserVersion"]) && whole(base["roomVersion"]) && str(base["journalMode"]) != "")
	for _, k := range []string{"animeCount", "seriesCount", "eventCount", "textEntryCount"} {
		manifestOK(whole(stats[k]))
	}
	list, _ := m["files"].([]any)
	manifestOK(len(list) == 1)
	entry, _ := list[0].(M)
	manifestOK(entry["path"] == db.Name && whole(entry["size"]))
	d, e := db.Open()
	validArchive(e == nil)
	defer d.Close()
	h := sha256.New()
	n, e := io.Copy(h, io.LimitReader(d, (256<<20)+1))
	validArchive(e == nil && n > 0 && n <= 256<<20)
	if n != num(entry["size"]) || entry["sha256"] != hex.EncodeToString(h.Sum(nil)) {
		fail(422, "CHECKSUM_MISMATCH")
	}
	return M{"backupId": m["backupId"], "formatVersion": v, "backupType": kind, "backupTime": date["timestamp"], "versionCode": app["versionCode"], "statistics": fields(stats, "animeCount seriesCount eventCount textEntryCount"), "sizeBytes": f.Size, "sha256": f.Digest, "originalFileName": f.Name}
}
