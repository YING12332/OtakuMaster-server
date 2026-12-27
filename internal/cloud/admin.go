package cloud

import (
	"embed"
	"github.com/gin-gonic/gin"
)

//go:embed web/*
var web embed.FS

func registerAdmin(r *gin.Engine) {
	r.GET("/admin", func(c *gin.Context) { c.Redirect(302, "/admin/") })
	for path, mime := range map[string]string{"index.html": "text/html; charset=utf-8", "style.css": "text/css; charset=utf-8", "app.js": "text/javascript; charset=utf-8", "sky.svg": "image/svg+xml"} {
		data, err := web.ReadFile("web/" + path)
		must(err)
		if path == "index.html" {
			path = ""
		}
		r.GET("/admin/"+path, func(c *gin.Context) {
			c.Header("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' blob:; connect-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
			c.Header("X-Content-Type-Options", "nosniff")
			c.Header("Referrer-Policy", "no-referrer")
			c.Header("Cache-Control", "no-cache")
			c.Data(200, mime, data)
		})
	}
}
