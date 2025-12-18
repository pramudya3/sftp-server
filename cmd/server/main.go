package main

import (
	"log"

	"github.com/pramudya3/sftp-server/internal/auth"
	"github.com/pramudya3/sftp-server/internal/config"
	"github.com/pramudya3/sftp-server/internal/server"
)

func main() {
	// 1. Load Configuration
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	// 2. Initialize Dependencies
	authenticator := auth.NewAuthenticator()

	// 3. Create Server
	srv := server.New(cfg, authenticator)

	// 4. Start Server
	if err := srv.Start(); err != nil {
		log.Fatalf("Server exited with error: %v", err)
	}
}
