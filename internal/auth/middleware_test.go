package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"digital-wallet-prototype-go/internal/config"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

func TestNew_HS256(t *testing.T) {
	a, err := New(config.AuthConfig{HS256Secret: "s"})
	if err != nil {
		t.Fatal(err)
	}
	if a.keyFunc() == nil {
		t.Fatal("expected HS256 keyFunc")
	}
}

func TestNew_invalidJWKSURL(t *testing.T) {
	_, err := New(config.AuthConfig{JWKSURL: "://bad"})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestMiddleware_missingHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	a, err := New(config.AuthConfig{HS256Secret: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.Use(a.Middleware())
	r.GET("/x", func(c *gin.Context) { c.Status(200) })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("code %d", w.Code)
	}
}

func TestMiddleware_invalidBearer(t *testing.T) {
	gin.SetMode(gin.TestMode)
	a, _ := New(config.AuthConfig{HS256Secret: "secret"})
	r := gin.New()
	r.Use(a.Middleware())
	r.GET("/x", func(c *gin.Context) { c.Status(200) })

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "not-bearer x")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("code %d", w.Code)
	}
}

func TestMiddleware_HS256_ok(t *testing.T) {
	gin.SetMode(gin.TestMode)
	a, err := New(config.AuthConfig{HS256Secret: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.Use(a.Middleware())
	var gotUser, gotEmail string
	r.GET("/x", func(c *gin.Context) {
		gotUser = c.GetString("user_id")
		gotEmail = c.GetString("email")
		c.Status(http.StatusOK)
	})

	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "sub-1",
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
		Email: "e@e.com",
	})
	s, err := tok.SignedString([]byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer "+s)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || gotUser != "sub-1" || gotEmail != "e@e.com" {
		t.Fatalf("code=%d user=%q email=%q", w.Code, gotUser, gotEmail)
	}
}

func TestMiddleware_wrongIssuer(t *testing.T) {
	gin.SetMode(gin.TestMode)
	a, _ := New(config.AuthConfig{HS256Secret: "secret", Issuer: "iss-want"})
	r := gin.New()
	r.Use(a.Middleware())
	r.GET("/x", func(c *gin.Context) { c.Status(200) })

	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "sub",
			Issuer:    "other",
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	})
	s, _ := tok.SignedString([]byte("secret"))
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer "+s)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("code %d", w.Code)
	}
}

func TestMiddleware_wrongAudience(t *testing.T) {
	gin.SetMode(gin.TestMode)
	a, _ := New(config.AuthConfig{HS256Secret: "secret", Audience: "aud-want"})
	r := gin.New()
	r.Use(a.Middleware())
	r.GET("/x", func(c *gin.Context) { c.Status(200) })

	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "sub",
			Audience:  jwt.ClaimStrings{"other"},
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	})
	s, _ := tok.SignedString([]byte("secret"))
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer "+s)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("code %d", w.Code)
	}
}

func TestMiddleware_missingSubject(t *testing.T) {
	gin.SetMode(gin.TestMode)
	a, _ := New(config.AuthConfig{HS256Secret: "secret"})
	r := gin.New()
	r.Use(a.Middleware())
	r.GET("/x", func(c *gin.Context) { c.Status(200) })

	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	})
	s, _ := tok.SignedString([]byte("secret"))
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer "+s)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("code %d", w.Code)
	}
}

func TestMiddleware_noJWTVerifier(t *testing.T) {
	gin.SetMode(gin.TestMode)
	a, err := New(config.AuthConfig{HS256Secret: ""})
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.Use(a.Middleware())
	r.GET("/x", func(c *gin.Context) { c.Status(200) })

	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "sub",
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	})
	s, _ := tok.SignedString([]byte("any"))
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer "+s)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("code %d", w.Code)
	}
}

func TestHasAudience(t *testing.T) {
	if !hasAudience(jwt.ClaimStrings{"a", "b"}, "b") {
		t.Fatal("expected true")
	}
	if hasAudience(jwt.ClaimStrings{"a"}, "b") {
		t.Fatal("expected false")
	}
}
