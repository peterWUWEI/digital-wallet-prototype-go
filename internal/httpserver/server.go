package httpserver

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"digital-wallet-prototype-go/internal/api/v1"
	"digital-wallet-prototype-go/internal/apidocs"
	"digital-wallet-prototype-go/internal/auth"
	"digital-wallet-prototype-go/internal/config"
	dbconn "digital-wallet-prototype-go/internal/db"
	"digital-wallet-prototype-go/internal/paymentgateway"

	"github.com/gin-gonic/gin"
)

func New(cfg config.Config, db *sql.DB) *http.Server {
	r := gin.New()
	r.Use(gin.Recovery())

	apidocs.Register(r)

	r.GET("/health", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 500*time.Millisecond)
		defer cancel()

		if err := dbconn.Ping(ctx, db); err != nil {
			c.String(http.StatusServiceUnavailable, "database is not connected")
			return
		}
		c.String(http.StatusOK, "database is connected, the service is listening at port 8080")
	})

	mockPSP := paymentgateway.NewMock()
	paymentgateway.RegisterMockHTTP(r.Group("/mock/payment-gateway/v1"), mockPSP)

	auther, err := auth.New(cfg.Auth)
	if err != nil {
		// Fail closed: if auth config is invalid we should not start accepting traffic.
		panic(err)
	}
	protected := r.Group("")
	protected.Use(auther.Middleware())
	v1.Register(protected, cfg, db, mockPSP)

	return &http.Server{
		Addr:              cfg.HTTP.Addr,
		Handler:           r,
		ReadHeaderTimeout: 5 * time.Second,
	}
}

