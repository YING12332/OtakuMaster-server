package version

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type Repo interface {
	GetLatest(platform, channel string) (*VersionInfo, error)
}

type FileRepo struct {
	BaseDir string // e.g. /data/version
}

func (r *FileRepo) GetLatest(platform, channel string) (*VersionInfo, error) {
	if platform == "" {
		platform = "android"
	}
	if channel == "" {
		channel = "stable"
	}
	dir := filepath.Join(r.BaseDir, platform)
	p := filepath.Join(dir, fmt.Sprintf("%s.json", channel))

	b, err := os.ReadFile(p)
	if err != nil {
		// 如果文件不存在，自动创建默认配置文件和目录
		if os.IsNotExist(err) {
			if err := os.MkdirAll(dir, 0755); err != nil {
				return nil, fmt.Errorf("failed to create directory: %w", err)
			}
			defaultInfo := VersionInfo{
				LatestVersionCode:       20101,
				LatestVersionName:       "2.1.1",
				MinSupportedVersionCode: 20000,
				MinSupportedVersionName: "2.0.0",
				DownloadURL:             "http://ying12332.top/download/latest",
				ReleaseNotes:            "增加部分文本优化，修复了系列删除逻辑",
				ForceUpdate:             false,
				ForceUpdateMessage:      "该版本已停止服务，请立即更新",
				ChecksumSha256:          "79389a016699ddbebd3c0dab559bc636a96767544861f80eb1a3227606957e13",
				ApkSizeBytes:            42805032,
			}
			defaultBytes, _ := json.MarshalIndent(defaultInfo, "", "  ")
			if err := os.WriteFile(p, defaultBytes, 0644); err != nil {
				return nil, fmt.Errorf("failed to create default %s.json: %w", channel, err)
			}
			return &defaultInfo, nil
		}
		return nil, err
	}
	var v VersionInfo
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, err
	}
	return &v, nil
}
