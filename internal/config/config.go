package config

import (
	"log"
	"os"

	"github.com/joho/godotenv"
)

// Config holds all application configuration.
type Config struct {
	Host                    string
	Port                    string
	HostKeyPath             string
	AWSAccessKeyID          string
	AWSSecretAccessKey      string
	AWSDefaultRegion        string
	AWSBucket               string
	AWSUsePathStyleEndpoint string
}

// Load reads configuration from .env file and environment variables.
func Load() (*Config, error) {
	// Load .env file if present, ignore error as it might not exist in prod
	_ = godotenv.Load()

	cfg := &Config{
		Host:                    os.Getenv("HOST"),
		Port:                    os.Getenv("PORT"),
		HostKeyPath:             os.Getenv("HOST_KEY_PATH"),
		AWSAccessKeyID:          os.Getenv("AWS_ACCESS_KEY_ID"),
		AWSSecretAccessKey:      os.Getenv("AWS_SECRET_ACCESS_KEY"),
		AWSDefaultRegion:        os.Getenv("AWS_DEFAULT_REGION"),
		AWSBucket:               os.Getenv("AWS_BUCKET"),
		AWSUsePathStyleEndpoint: os.Getenv("AWS_USE_PATH_STYLE_ENDPOINT"),
	}

	if cfg.AWSBucket == "" {
		log.Println("Warning: AWS_BUCKET is not set")
	}

	return cfg, nil
}
