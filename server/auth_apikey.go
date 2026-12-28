package server

import (
	"crypto/subtle"
	"net"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/ollamax/ollamax/envconfig"
)

// apiKeyAuthMiddleware enforces Bearer authentication when OLLAMAX_API_KEY is set.
// Non-loopback clients must always provide the key. Loopback clients are exempt
// by default so local GUI/CLI tools do not lock themselves out, EXCEPT:
//   - requests carrying reverse-proxy headers (X-Forwarded-For, X-Real-IP, Forwarded):
//     a reverse proxy listening on loopback could otherwise expose the service
//     to external clients while appearing to originate from 127.0.0.1;
//   - OLLAMAX_API_KEY_STRICT=1, which requires the key on loopback as well.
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
		strict := envconfig.Bool("OLLAMAX_API_KEY_STRICT")()
		forwarded := c.GetHeader("X-Forwarded-For") != "" ||
			c.GetHeader("X-Real-IP") != "" ||
			c.GetHeader("Forwarded") != ""
		if !strict && !forwarded && isLoopbackRemoteAddr(c.Request.RemoteAddr) {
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
