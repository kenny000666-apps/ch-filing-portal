package main

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"
)

//go:embed static
var embeddedStatic embed.FS

// version is overridden at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	cfg, err := loadConfig()
	if err != nil {
		log.Fatalf("configuration error: %v", err)
	}
	cfg.applyEnvOverrides()
	run(cfg)
}

func run(cfg Config) {
	creds, err := cfg.loadCredentials()
	if err != nil {
		log.Fatalf("credential error: %v", err)
	}
	staticFS, err := fs.Sub(embeddedStatic, "static")
	if err != nil {
		log.Fatalf("embed static UI: %v", err)
	}

	app := NewApp(cfg, creds, staticFS, version)
	if !app.audit.Writable() {
		log.Printf("WARNING: audit log %q is not writable; preview and submit will fail closed", cfg.Audit.Path)
	}
	if creds.PresenterID == "" || creds.PresenterAuthCode == "" {
		log.Printf("WARNING: CH_PRESENTER_ID and/or CH_PRESENTER_AUTH_CODE are absent; submit and status polling will fail closed")
	}
	if creds.PackageReference == "" {
		log.Printf("WARNING: package reference is absent; set CH_PACKAGE_REFERENCE (or gateway.packageReference); submit will fail closed")
	}
	log.Printf("ch-filing-portal %s starting: company=%s gateway=%s test=%t audit=%s bind=%s",
		version, cfg.Filing.Company.Number, cfg.Gateway.URL, cfg.Gateway.GatewayTest, cfg.Audit.Path, cfg.Server.Bind)

	srv := &http.Server{
		Addr:              cfg.Server.Bind,
		Handler:           app.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Printf("graceful shutdown failed: %v", err)
		}
	}
}
