package http

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/YING12332/OtakuMaster-server/internal/cloud"
	"github.com/YING12332/OtakuMaster-server/internal/config"
	"github.com/gin-gonic/gin"
)

func RegisterRoutes(r *gin.Engine) *cloud.Server {
	cfg := config.Cfg
	var trusted []string
	if v := os.Getenv("OTAKU_TRUSTED_PROXIES"); v != "" {
		trusted = strings.Split(v, ",")
	}
	if err := r.SetTrustedProxies(trusted); err != nil {
		panic(err)
	}
	root := os.Getenv("OTAKU_CLOUD_DIR")
	if root == "" {
		root = filepath.Join(filepath.Dir(cfg.ApkDir), "cloud")
	}
	server, err := cloud.Open(root, cfg.ApkDir, cfg.VersionDataDir)
	if err != nil {
		panic(err)
	}
	server.Register(r)
	return server
}
