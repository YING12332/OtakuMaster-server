package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/YING12332/OtakuMaster-server/internal/config"
	httpx "github.com/YING12332/OtakuMaster-server/internal/http"
	"github.com/gin-gonic/gin"
)

func main() {
	config.Load()

	if err := os.MkdirAll(config.Cfg.ApkDir, 0755); err != nil {
		fmt.Printf("创建 ApkDir 失败: %v\n", err)
	}
	if err := os.MkdirAll(config.Cfg.VersionDataDir, 0755); err != nil {
		fmt.Printf("创建 VersionDataDir 失败: %v\n", err)
	}

	r := gin.New()
	r.Use(gin.Recovery())

	r.GET("/health", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "ok"})
	})

	server := httpx.RegisterRoutes(r)
	defer server.Close()

	addr := fmt.Sprintf(":%s", config.Cfg.HTTPPort)
	err := r.Run(addr)
	if err != nil {
		errStr := err.Error()
		if strings.Contains(errStr, "address already in use") ||
			strings.Contains(errStr, "Only one usage of each socket address") ||
			strings.Contains(errStr, "bind: ") {
			fmt.Printf("\n=======================================================\n")
			fmt.Printf("[致命错误] 项目启动失败：端口 %s 已被占用！\n", config.Cfg.HTTPPort)
			fmt.Printf("请在配置文件(.env 或 docker-compose.yml)中修改端口配置，\n")
			fmt.Printf("防止端口冲突。修改完成后再重试。\n")
			fmt.Printf("=======================================================\n\n")
			os.Exit(1)
		}
		fmt.Printf("\n[致命错误] 项目启动失败：%v\n\n", err)
		os.Exit(1)
	}
}
