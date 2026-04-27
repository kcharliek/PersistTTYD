package main

import (
	"log"
	"os"

	"persistttyd/internal/app"
)

func main() {
	logger := log.New(os.Stdout, "persistttyd ", log.LstdFlags|log.Lmicroseconds)

	config := app.LoadConfigFromEnv()
	server, err := app.NewServer(config, logger)
	if err != nil {
		logger.Fatalf("startup failed: %v", err)
	}

	if err := server.Run(); err != nil {
		logger.Fatalf("server failed: %v", err)
	}
}
