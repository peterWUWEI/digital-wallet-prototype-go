package v1

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestRequestRemoteAddrIsLoopback(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		name   string
		addr   string
		expect bool
	}{
		{"ipv4 loopback", "127.0.0.1:12345", true},
		{"ipv6 loopback", "[::1]:12345", true},
		{"ipv6 loopback with zone", "[::1%lo0]:12345", true},
		{"ipv4-mapped loopback", "[::ffff:127.0.0.1]:12345", true},
		{"non-loopback", "192.168.1.1:80", false},
		{"docker bridge style", "172.17.0.1:54321", false},
		{"empty", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest("GET", "/", nil)
			req.RemoteAddr = tc.addr
			c, _ := gin.CreateTestContext(w)
			c.Request = req
			require.Equal(t, tc.expect, requestRemoteAddrIsLoopback(c))
		})
	}
}

func TestWalletUnfreezeRequestRemoteOK(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "172.17.0.1:12345"
	c, _ := gin.CreateTestContext(w)
	c.Request = req
	require.False(t, WalletUnfreezeRequestRemoteOK(c, false))
	require.True(t, WalletUnfreezeRequestRemoteOK(c, true))
}
