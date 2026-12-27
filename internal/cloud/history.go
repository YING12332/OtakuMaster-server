package cloud

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Only APKs actually hosted on the old update service are in this catalog.
// Codes and package names come from aapt, notes from the release journal.
//
//go:embed history.json
var historicalCatalog []byte

type historicalAPK struct {
	VersionName string
	VersionCode int64
	PackageName string
	SHA256      string
	Notes       string
}

// Runs before requests are accepted. Never replace an existing release,
// edit the current pointer, or treat an unknown APK as a published release.
func (s *Server) importHistory(catalog []byte) error {
	var list []historicalAPK
	if err := json.Unmarshal(catalog, &list); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current int64
	err = tx.QueryRow(`SELECT coalesce(max(data->>'$.version.latestVersionCode'),0)
        FROM records WHERE kind='release' AND data->>'state'='CURRENT'`).Scan(&current)
	if err != nil || current == 0 {
		return err
	}
	added, skipped := 0, 0
	for _, a := range list {
		if a.VersionCode >= current || a.VersionCode <= 0 || !versionPattern.MatchString(a.VersionName) {
			continue
		}
		var existing int
		err = tx.QueryRow(`SELECT count(*) FROM records WHERE kind='release'
            AND (data->>'$.version.latestVersionCode'=? OR data->>'$.version.latestVersionName'=?)`, a.VersionCode, a.VersionName).Scan(&existing)
		if err != nil {
			return err
		}
		if existing > 0 {
			continue
		}
		v := M{"latestVersionName": a.VersionName, "latestVersionCode": a.VersionCode, "releaseNotes": a.Notes, "checksumSha256": a.SHA256,
			"minSupportedVersionCode": nil, "minSupportedVersionName": nil, "forceUpdate": nil, "forceUpdateMessage": nil}
		path := filepath.Join(s.apkDir, apkName(v))
		info, e := os.Lstat(path)
		if e != nil || !info.Mode().IsRegular() || !fileMatches(path, a.SHA256) || !validAPK(path) {
			skipped++
			continue
		}
		v["apkSizeBytes"] = info.Size()
		v["downloadUrl"] = releaseURL(v)
		id := "history-" + a.VersionName
		record := M{"releaseId": id, "state": "ARCHIVED", "legacy": true, "version": v, "packageName": a.PackageName,
			"createdAt": millis(), "publishedAt": nil, "fileModifiedAt": info.ModTime().UnixMilli()}
		if _, err = tx.Exec("INSERT INTO records VALUES('release',?,?)", id, encode(record)); err != nil {
			return err
		}
		added++
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if added+skipped > 0 {
		level := "INFO"
		if skipped > 0 {
			level = "WARN"
		}
		s.runtime.event(level, fmt.Sprintf("历史版本导入 %d 条，文件缺失或校验失败 %d 条", added, skipped))
	}
	return nil
}
