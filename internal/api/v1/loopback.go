package v1

import (
	"net"
	"strings"

	"github.com/gin-gonic/gin"
)

// WalletUnfreezeRequestRemoteOK reports whether POST /wallet/unfreeze may run for this TCP peer.
// When allowNonLoopback is true (e.g. WALLET_UNFREEZE_ALLOW_NON_LOOPBACK in Docker), the check is skipped.
// Otherwise uses Request.RemoteAddr only (not ClientIP / X-Forwarded-For).
func WalletUnfreezeRequestRemoteOK(c *gin.Context, allowNonLoopback bool) bool {
	if allowNonLoopback {
		return true
	}
	return requestRemoteAddrIsLoopback(c)
}

// requestRemoteAddrIsLoopback reports whether the direct TCP peer is loopback.
func requestRemoteAddrIsLoopback(c *gin.Context) bool {
	addr := strings.TrimSpace(c.Request.RemoteAddr)
	if addr == "" {
		return false
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	host = normalizeIPHost(host)
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func normalizeIPHost(host string) string {
	host = strings.TrimSpace(host)
	if i := strings.IndexByte(host, '%'); i >= 0 {
		host = host[:i]
	}
	if len(host) >= 2 && host[0] == '[' && host[len(host)-1] == ']' {
		host = host[1 : len(host)-1]
	}
	return host
}
