package main

import (
	"fmt"
	"os"
	"time"

	"digital-wallet-prototype-go/internal/config"

	"github.com/golang-jwt/jwt/v5"
)

func main() {
	config.LoadDotEnv()

	secret := os.Getenv("JWT_HS256_SECRET")
	if secret == "" {
		secret = "dev-secret"
	}

	userID := os.Getenv("JWT_SUB")
	if userID == "" {
		userID = "11111111-1111-1111-1111-111111111111"
	}

	email := os.Getenv("JWT_EMAIL")
	if email == "" {
		email = "test@example.com"
	}

	now := time.Now()

	claims := jwt.MapClaims{
		"sub":   userID,
		"email": email,
		"iat":   now.Unix(),
		"exp":   now.Add(24 * time.Hour).Unix(),
	}

	t := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	s, err := t.SignedString([]byte(secret))
	if err != nil {
		panic(err)
	}
	fmt.Println(s)
}

