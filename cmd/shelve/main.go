package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	appconfig "github.com/AhmedA3001894/Shelve_Api.git/internal/config"
	"github.com/AhmedA3001894/Shelve_Api.git/internal/controllers"
	"github.com/AhmedA3001894/Shelve_Api.git/internal/database"
	"github.com/AhmedA3001894/Shelve_Api.git/internal/database/migrations"
)

func main() {
	cfg, err := appconfig.Load()
	if err != nil {
		log.Fatal(err)
	}

	connectCtx, cancelConnect := context.WithTimeout(context.Background(), 10*time.Second)
	pool, err := database.Open(connectCtx, cfg.DatabaseURL)
	cancelConnect()
	if err != nil {
		log.Fatalf("connect to PostgreSQL: %v", err)
	}
	defer pool.Close()

	migrateCtx, cancelMigrate := context.WithTimeout(context.Background(), 30*time.Second)
	err = migrations.MigratePostgres(migrateCtx, pool)
	cancelMigrate()
	if err != nil {
		log.Fatalf("initialize PostgreSQL schema: %v", err)
	}

	if err := os.MkdirAll(cfg.UploadDir, 0o750); err != nil {
		log.Fatalf("create uploads directory: %v", err)
	}

	server := &http.Server{
		Addr: ":" + cfg.Port,
		Handler: controllers.New(pool, controllers.Config{
			JWTSecret:           cfg.JWTSecret,
			UploadDir:           cfg.UploadDir,
			AnthropicKey:        cfg.AnthropicKey,
			Origins:             cfg.Origins,
			Mailer:              cfg.Mailer,
			VerificationBaseURL: cfg.VerificationBaseURL,
			AdminUsername:       cfg.AdminUsername,
			AdminPassword:       cfg.AdminPassword,
			DeveloperUsername:   cfg.DeveloperUsername,
			DeveloperPassword:   cfg.DeveloperPassword,
		}).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      35 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serverErrors := make(chan error, 1)
	go func() {
		log.Printf("Shelve API listening on :%s", cfg.Port)
		serverErrors <- server.ListenAndServe()
	}()

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("HTTP server: %v", err)
		}
	case <-signals:
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			log.Printf("graceful shutdown failed: %v", err)
			_ = server.Close()
		}
	}
}
