package config

import (
	"os"
	"path/filepath"

	"github.com/joho/godotenv"
)

type Config struct {
	HTTPPort       string
	MysqlDSN       string
	MinioEndpoint  string
	MinioAccessKey string
	MinioSecretKey string
	MinioBucket    string
	DataDir        string
	VersionDataDir string
	ApkDir         string
}

var Cfg *Config

func Load() {
	_ = godotenv.Load()

	dataDir := getEnv("DATA_DIR", "./data")

	// 优先读取 APK_DIR，如果没有则拼接
	apkDir := getEnv("APK_DIR", "")
	if apkDir == "" {
		apkDir = filepath.Join(dataDir, "apks")
	}

	versionDataDir := getEnv("VERSION_DATA_DIR", "")
	if versionDataDir == "" {
		versionDataDir = filepath.Join(dataDir, "version", "android")
	}

	Cfg = &Config{
		HTTPPort:       getEnv("APP_PORT", "8080"),
		MysqlDSN:       getEnv("MYSQL_DSN", ""),
		MinioEndpoint:  getEnv("MINIO_ENDPOINT", "localhost:9000"),
		MinioAccessKey: getEnv("MINIO_ACCESS_KEY", ""),
		MinioSecretKey: getEnv("MINIO_SECRET_KEY", ""),
		MinioBucket:    getEnv("MINIO_BUCKET", "otaku-backups"),
		DataDir:        dataDir,
		VersionDataDir: versionDataDir,
		ApkDir:         apkDir,
	}
}

func getEnv(key, fallback string) string {
	if value, exists := os.LookupEnv(key); exists {
		return value
	}
	return fallback
}
