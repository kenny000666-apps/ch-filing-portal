package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/kenny000666-apps/ch-filing-portal/config"
	"github.com/kenny000666-apps/ch-filing-portal/internal/audit"
	"github.com/kenny000666-apps/ch-filing-portal/internal/filing"
)

//go:embed web/*
var webAssets embed.FS

const maxRequestBytes = 1 << 20 // 1 MiB

type app struct {
	cfg       config.File
	getenv    func(string) string
	audit     *audit.Logger
	submitter *filing.Submitter
	now       func() time.Time
	random    io.Reader
	indexHTML []byte
}

func newApp(
	cfg config.File,
	getenv func(string) string,
	auditLogger *audit.Logger,
	submitter *filing.Submitter,
	now func() time.Time,
	random io.Reader,
) (*app, error) {
	index, err := webAssets.ReadFile("web/index.html")
	if err != nil {
		return nil, fmt.Errorf("read embedded index.html: %w", err)
	}
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	if now == nil {
		now = time.Now
	}
	if random == nil {
		random = rand.Reader
	}
	return &app{
		cfg:       cfg,
		getenv:    getenv,
		audit:     auditLogger,
		submitter: submitter,
		now:       now,
		random:    random,
		indexHTML: index,
	}, nil
}

func (a *app) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.handleIndex)
	mux.HandleFunc("GET /healthz", a.handleHealth)
	mux.HandleFunc("GET /api/cs01", a.handleCS01)
	mux.HandleFunc("POST /api/preview", a.handlePreview)
	mux.HandleFunc("POST /api/submit", a.handleSubmit)
	mux.HandleFunc("GET /static/", a.handleStatic)
	return recoverPanics(securityHeaders(mux))
}

func (a *app) handleIndex(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(a.indexHTML)
}

func (a *app) handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "ok\n")
}

func (a *app) handleCS01(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, a.cfg.Filing)
}

func (a *app) handleStatic(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/static/")
	if name == "" || strings.Contains(name, "..") || strings.Contains(name, "/") || strings.Contains(name, "\\") {
		http.NotFound(w, r)
		return
	}
	data, err := webAssets.ReadFile("web/" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	switch {
	case strings.HasSuffix(name, ".js"):
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	case strings.HasSuffix(name, ".css"):
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	default:
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (a *app) handlePreview(w http.ResponseWriter, r *http.Request) {
	f, err := a.decodeFiling(w, r)
	if err != nil {
		a.audit.Log("preview", "failure", "invalid request payload")
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := filing.Validate(f, a.now()); err != nil {
		a.audit.Log("preview", "failure", err.Error())
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	creds := filing.LoadCredentials(a.getenv)
	rt := a.cfg.Runtime.WithEnv(a.getenv)
	redact := r.URL.Query().Get("redact") == "1"

	doc, placeholders, err := filing.Render(
		f, rt, creds, a.now(), a.random,
		filing.RenderOptions{RedactSecrets: redact},
	)
	if err != nil {
		a.audit.Log("preview", "failure", "render failed: "+err.Error())
		writeError(w, http.StatusInternalServerError, "could not render submission document")
		return
	}

	reason := "rendered submission document"
	if redact {
		reason += " (credentials redacted for browser view)"
	}
	if len(placeholders) > 0 {
		reason += "; placeholders: " + strings.Join(placeholders, ",")
	}
	a.audit.Log("preview", "success", reason)

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Content-Disposition", "inline; filename=\"cs01-preview.xml\"")
	w.Header().Set("X-CH-Placeholders", strings.Join(placeholders, ","))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(doc)
}

func (a *app) handleSubmit(w http.ResponseWriter, r *http.Request) {
	// Credentials are checked before the request body is read so that an
	// unconfigured deployment always fails closed, naming the missing variable.
	creds := filing.LoadCredentials(a.getenv)
	if err := creds.Validate(); err != nil {
		a.audit.Log("submit", "failure", err.Error())
		writeCredentialError(w, err)
		return
	}

	rt := a.cfg.Runtime.WithEnv(a.getenv)
	if strings.TrimSpace(rt.PackageReference) == "" || config.IsPlaceholder(rt.PackageReference) {
		msg := "CH_PACKAGE_REFERENCE is not configured; Companies House requires the software package reference issued to the presenter"
		a.audit.Log("submit", "failure", msg)
		writeError(w, http.StatusServiceUnavailable, msg)
		return
	}

	f, err := a.decodeFiling(w, r)
	if err != nil {
		a.audit.Log("submit", "failure", "invalid request payload")
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := filing.ValidateForSubmission(f, a.now()); err != nil {
		a.audit.Log("submit", "failure", err.Error())
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	doc, _, err := filing.Render(f, rt, creds, a.now(), a.random, filing.RenderOptions{})
	if err != nil {
		a.audit.Log("submit", "failure", "render failed: "+err.Error())
		writeError(w, http.StatusInternalServerError, "could not render submission document")
		return
	}

	submitter := &filing.Submitter{GatewayURL: rt.GatewayURL}
	if a.submitter != nil {
		submitter.Client = a.submitter.Client
	}
	result, err := submitter.Submit(r.Context(), doc)
	if err != nil {
		a.audit.Log("submit", "failure", "transmission error: "+err.Error())
		writeError(w, http.StatusBadGateway, "gateway transmission failed; nothing was accepted by Companies House")
		return
	}
	if !result.Accepted {
		reason := result.Reason
		if reason == "" {
			reason = fmt.Sprintf("gateway did not accept submission (HTTP %d)", result.HTTPStatus)
		}
		a.audit.Log("submit", "failure", reason)
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"outcome":         "rejected",
			"httpStatus":      result.HTTPStatus,
			"message":         "Companies House did not accept the submission: " + reason,
			"gatewayResponse": string(result.ResponseBody),
		})
		return
	}

	reason := fmt.Sprintf("gateway accepted submission (HTTP %d)", result.HTTPStatus)
	a.audit.Log("submit", "success", reason)
	writeJSON(w, http.StatusOK, map[string]any{
		"outcome":         "submitted",
		"httpStatus":      result.HTTPStatus,
		"message":         "Companies House acknowledged receipt; processing is asynchronous",
		"gatewayResponse": string(result.ResponseBody),
	})
}

func (a *app) decodeFiling(w http.ResponseWriter, r *http.Request) (config.Filing, error) {
	if r.Body == nil {
		return a.cfg.Filing, nil
	}
	body := http.MaxBytesReader(w, r.Body, maxRequestBytes)
	data, err := io.ReadAll(body)
	if err != nil {
		return config.Filing{}, fmt.Errorf("request body is too large or unreadable")
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return a.cfg.Filing, nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var f config.Filing
	if err := dec.Decode(&f); err != nil {
		return config.Filing{}, fmt.Errorf("invalid JSON payload: %w", err)
	}
	if dec.More() {
		return config.Filing{}, fmt.Errorf("invalid JSON payload: trailing data")
	}
	return f, nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeCredentialError(w http.ResponseWriter, err error) {
	var missing *filing.MissingCredentialError
	if errors.As(err, &missing) {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error":   err.Error(),
			"missing": missing.Name,
		})
		return
	}
	writeError(w, http.StatusServiceUnavailable, "required credentials are not configured")
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic serving %s %s", r.Method, r.URL.Path)
				http.Error(w, "internal server error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func main() {
	cfg, err := config.Default()
	if err != nil {
		log.Fatalf("configuration error: %v", err)
	}
	auditLogger := audit.New(os.Stderr)
	submitter := filing.NewSubmitter(cfg.Runtime.GatewayURL)
	a, err := newApp(cfg, os.Getenv, auditLogger, submitter, time.Now, rand.Reader)
	if err != nil {
		log.Fatalf("startup error: %v", err)
	}

	addr := strings.TrimSpace(os.Getenv("CH_PORTAL_ADDR"))
	if addr == "" {
		addr = ":8080"
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           a.routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          log.Default(),
	}
	log.Printf("ch-filing-portal listening on %s for company %s", addr, cfg.Filing.Company.Number)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("server error: %v", err)
	}
}
