package auth

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"digital-wallet-prototype-go/internal/config"

	"github.com/MicahParks/keyfunc/v3"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

type Claims struct {
	jwt.RegisteredClaims
	Email string `json:"email"`
}

type Authenticator struct {
	cfg      config.AuthConfig
	jwks     keyfunc.Keyfunc
	hsSecret []byte
}

func New(cfg config.AuthConfig) (*Authenticator, error) {
	a := &Authenticator{cfg: cfg, hsSecret: []byte(cfg.HS256Secret)}

	if cfg.JWKSURL != "" {
		jwks, err := keyfunc.NewDefault([]string{cfg.JWKSURL})
		if err != nil {
			return nil, err
		}
		a.jwks = jwks
	}

	return a, nil
}

func (a *Authenticator) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		raw := c.GetHeader("Authorization")
		if raw == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing Authorization header"})
			return
		}

		parts := strings.SplitN(raw, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid Authorization header"})
			return
		}

		tokenStr := strings.TrimSpace(parts[1])
		claims := &Claims{}

		keyFunc := a.keyFunc()
		if keyFunc == nil {
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "jwt verifier not configured"})
			return
		}

		token, err := jwt.ParseWithClaims(tokenStr, claims, keyFunc, jwt.WithLeeway(30*time.Second))
		if err != nil || token == nil || !token.Valid {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
			return
		}

		if a.cfg.Issuer != "" && claims.Issuer != a.cfg.Issuer {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid issuer"})
			return
		}

		if a.cfg.Audience != "" && !hasAudience(claims.Audience, a.cfg.Audience) {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid audience"})
			return
		}

		userID := strings.TrimSpace(claims.Subject)
		if userID == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing subject"})
			return
		}

		c.Set("user_id", userID)
		if claims.Email != "" {
			c.Set("email", claims.Email)
		}
		c.Next()
	}
}

func (a *Authenticator) keyFunc() jwt.Keyfunc {
	if a.jwks != nil {
		return a.jwks.Keyfunc
	}
	if len(a.hsSecret) > 0 {
		return func(t *jwt.Token) (any, error) {
			if t.Method == nil || t.Method.Alg() != jwt.SigningMethodHS256.Alg() {
				return nil, errors.New("unexpected signing method")
			}
			return a.hsSecret, nil
		}
	}
	return nil
}

func hasAudience(auds jwt.ClaimStrings, want string) bool {
	for _, a := range auds {
		if a == want {
			return true
		}
	}
	return false
}

