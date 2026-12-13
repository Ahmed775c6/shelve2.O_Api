package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/AhmedA3001894/Shelve_Api.git/internal/mailer"
	"github.com/joho/godotenv"
)

type Config struct {
	DatabaseURL         string
	JWTSecret           []byte
	Port                string
	UploadDir           string
	AnthropicKey        string
	Origins             map[string]struct{}
	Mailer              mailer.Sender
	VerificationBaseURL string
	AdminUsername       string
	AdminPassword       string
	DeveloperUsername   string
	DeveloperPassword   string
}

func Load() (Config, error) {
	if err := loadDotEnv(); err != nil {
		return Config{}, fmt.Errorf("load .env: %w", err)
	}

	secret := strings.TrimSpace(os.Getenv("JWT_SECRET"))
	if len(secret) < 32 {
		return Config{}, errors.New("JWT_SECRET is required and must be at least 32 characters")
	}
	adminPassword := os.Getenv("ADMIN_PASSWORD")
	if len(adminPassword) < 12 {
		return Config{}, errors.New("ADMIN_PASSWORD is required and must be at least 12 characters")
	}
	adminUsername := envOr("ADMIN_USERNAME", "Ahmed")
	if strings.TrimSpace(adminUsername) == "" {
		return Config{}, errors.New("ADMIN_USERNAME cannot be empty")
	}
	developerUsername := strings.TrimSpace(os.Getenv("DEVELOPER_USERNAME"))
	developerPassword := os.Getenv("DEVELOPER_PASSWORD")
	if (developerUsername == "") != (developerPassword == "") {
		return Config{}, errors.New("DEVELOPER_USERNAME and DEVELOPER_PASSWORD must be configured together")
	}
	if developerPassword != "" && len(developerPassword) < 12 {
		return Config{}, errors.New("DEVELOPER_PASSWORD must be at least 12 characters")
	}
	if developerUsername != "" && strings.EqualFold(developerUsername, adminUsername) {
		return Config{}, errors.New("DEVELOPER_USERNAME must differ from ADMIN_USERNAME")
	}
	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "8080"
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return Config{}, errors.New("PORT must be a valid TCP port")
	}

	origins := strings.Split(os.Getenv("CORS_ORIGINS"), ",")
	if strings.TrimSpace(os.Getenv("CORS_ORIGINS")) == "" {
		origins = []string{
			"tauri://localhost",
			"http://tauri.localhost",
			"http://localhost:1420",
			"http://127.0.0.1:1420",
			"http://localhost:5173",
			"http://127.0.0.1:5173",
		}
	}
	allowedOrigins := make(map[string]struct{}, len(origins))
	for _, origin := range origins {
		origin = strings.TrimSpace(origin)
		if origin != "" {
			allowedOrigins[origin] = struct{}{}
		}
	}

	uploadDir := strings.TrimSpace(os.Getenv("UPLOAD_DIR"))
	if uploadDir == "" {
		uploadDir = "./uploads"
	}
	smtpHost := strings.TrimSpace(os.Getenv("SMTP_HOST"))
	smtpPortValue := strings.TrimSpace(os.Getenv("SMTP_PORT"))
	smtpUser := os.Getenv("SMTP_USERNAME")
	smtpPassword := os.Getenv("SMTP_PASSWORD")
	smtpFrom := strings.TrimSpace(os.Getenv("SMTP_FROM"))
	verificationBaseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("EMAIL_VERIFICATION_BASE_URL")), "/")
	var emailSender mailer.Sender
	if smtpHost != "" || smtpPortValue != "" || smtpUser != "" || smtpPassword != "" || smtpFrom != "" || verificationBaseURL != "" {
		if smtpHost == "" || smtpFrom == "" || verificationBaseURL == "" {
			return Config{}, errors.New("SMTP_HOST, SMTP_FROM, and EMAIL_VERIFICATION_BASE_URL are required to enable email")
		}
		verificationURL, err := url.ParseRequestURI(verificationBaseURL)
		if err != nil || (verificationURL.Scheme != "https" && verificationURL.Scheme != "http") || verificationURL.Host == "" {
			return Config{}, errors.New("EMAIL_VERIFICATION_BASE_URL must be an absolute HTTP or HTTPS URL")
		}
		smtpPort := 587
		if smtpPortValue != "" {
			smtpPort, err = strconv.Atoi(smtpPortValue)
			if err != nil || smtpPort < 1 || smtpPort > 65535 {
				return Config{}, errors.New("SMTP_PORT must be between 1 and 65535")
			}
		}
		emailSender, err = mailer.NewSMTP(smtpHost, smtpPort, smtpUser, smtpPassword, smtpFrom)
		if err != nil {
			return Config{}, fmt.Errorf("configure email delivery: %w", err)
		}
	}
	return Config{
		DatabaseURL:         envOr("POSTGRES_URL", "postgres://shelve:shelve@localhost:5432/shelve?sslmode=disable"),
		JWTSecret:           []byte(secret),
		Port:                port,
		UploadDir:           uploadDir,
		AnthropicKey:        strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY")),
		Origins:             allowedOrigins,
		Mailer:              emailSender,
		VerificationBaseURL: verificationBaseURL,
		AdminUsername:       adminUsername,
		AdminPassword:       adminPassword,
		DeveloperUsername:   developerUsername,
		DeveloperPassword:   developerPassword,
	}, nil
}

func loadDotEnv() error {
	if err := godotenv.Load(); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	workingDir, err := os.Getwd()
	if err != nil {
		return err
	}
	for dir := workingDir; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			envPath := filepath.Join(dir, ".env")
			if err := godotenv.Load(envPath); !errors.Is(err, os.ErrNotExist) {
				return err
			}
			return nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil
		}
	}
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
