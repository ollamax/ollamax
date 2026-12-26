package server

import (
	"crypto/subtle"
	"net"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/ollamax/ollamax/envconfig"
)

// apiKeyAuthMiddleware enforces Bearer authentication on requests coming from
// non-loopback clients when OLLAMAX_API_KEY is set (e.g. when exposing the local
// API on the LAN). Loopback requests are always exempt so the desktop GUI and
// local CLI tools never lock themselves out.
func apiKeyAuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		// CORS preflight requests never carry credentials; let cors.New handle them.
		if c.Request.Method == http.MethodOptions {
			c.Next()
			return
		}
		expected := strings.TrimSpace(envconfig.Var("OLLAMAX_API_KEY"))
		if expected == "" {
			c.Next()
			return
		}
		if isLoopbackRemoteAddr(c.Request.RemoteAddr) {
			c.Next()
			return
		}
		provided := ""
		if auth := c.GetHeader("Authorization"); strings.HasPrefix(auth, "Bearer ") {
			provided = strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		}
		if provided == "" {
			provided = strings.TrimSpace(c.GetHeader("x-api-key"))
		}
		if provided == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or missing API key"})
			return
		}
		c.Next()
	}
}

func isLoopbackRemoteAddr(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = strings.Trim(remoteAddr, "[]")
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
