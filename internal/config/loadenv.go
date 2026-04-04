package config

import (
	"errors"
	"log"
	"os"

	"github.com/joho/godotenv"
)

// LoadDotEnv loads environment variables from a .env file in the current working directory
// (typically the project root when you run `go run ./cmd/api`). Variables already set in the
// process environment are not overridden.
//
// A missing .env file is ignored so deployments can rely solely on OS or container env.
func LoadDotEnv() {
	err := godotenv.Load()
	if err == nil {
		return
	}
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	log.Printf("config: could not load .env: %v", err)
}
