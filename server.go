package main

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const maxRequestBody = 1 << 20 // 1 MiB

type App struct {
	cfg       Config
	creds     Credentials
	gateway   *GatewayClient
	audit     *AuditLog
	staticFS  fs.FS
	version   string
	startedAt time.Time
	now       func() time.Time

	mu             sync.Mutex
	lastSubmission string
}

func NewApp(cfg Config, creds Credentials, staticFS fs.FS, version string) *App {
	return &App{
		cfg:       cfg,
		creds:     creds,
		gateway:   NewGatewayClient(cfg.Gateway, version),
		audit:     NewAuditLog(cfg.Audit.Path),
		staticFS:  staticFS,
		version:   version,
		startedAt: time.Now().UTC(),
		now:       time.Now,
	}
}

func (a *App) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", a.handleIndex)
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(a.staticFS)))
	mux.HandleFunc("GET /healthz", a.handleHealth)
	mux.HandleFunc("GET /api/health", a.handleHealth)
	mux.HandleFunc("GET /api/config", a.handleConfig)
	mux.HandleFunc("GET /api/preview", a.handlePreview)
	mux.HandleFunc("POST /api/preview", a.handlePreview)
	mux.HandleFunc("POST /api/submit", a.handleSubmit)
	mux.HandleFunc("GET /api/status", a.handleStatus)
	mux.HandleFunc("GET /api/audit", a.handleAudit)
	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; base-uri 'none'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}

func (a *App) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	b, err := fs.ReadFile(a.staticFS, "index.html")
	if err != nil {
		http.Error(w, "UI not found", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=UTF-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}

type gatewayView struct {
	URL                        string `json:"url"`
	Class                      string `json:"class"`
	FormIdentifier             string `json:"formIdentifier"`
	GatewayTest                bool   `json:"gatewayTest"`
	SenderEmail                string `json:"senderEmail"`
	PackageReferenceConfigured bool   `json:"packageReferenceConfigured"`
}

type configView struct {
	Filing           Filing              `json:"filing"`
	Gateway          gatewayView         `json:"gateway"`
	Credentials      CredentialStatus    `json:"credentials"`
	MissingForSubmit []MissingCredential `json:"missingForSubmit"`
	Warnings         []string            `json:"warnings"`
	Validation       []string            `json:"validation"`
	ServerTime       time.Time           `json:"serverTime"`
	Version          string              `json:"version"`
}

func (a *App) handleConfig(w http.ResponseWriter, r *http.Request) {
	now := a.now().UTC()
	writeJSON(w, http.StatusOK, configView{
		Filing: a.cfg.Filing,
		Gateway: gatewayView{
			URL:                        a.cfg.Gateway.URL,
			Class:                      a.cfg.Gateway.Class,
			FormIdentifier:             a.cfg.Gateway.FormIdentifier,
			GatewayTest:                a.cfg.Gateway.GatewayTest,
			SenderEmail:                a.cfg.Gateway.SenderEmail,
			PackageReferenceConfigured: a.creds.PackageReference != "",
		},
		Credentials:      a.creds.status(),
		MissingForSubmit: a.creds.missingForSubmit(a.cfg),
		Warnings:         a.warnings(a.cfg.Filing),
		Validation:       a.cfg.Filing.Validate(now),
		ServerTime:       now,
		Version:          a.version,
	})
}

type previewResponse struct {
	OK               bool                `json:"ok"`
	Errors           []string            `json:"errors,omitempty"`
	MissingForSubmit []MissingCredential `json:"missingForSubmit,omitempty"`
	Warnings         []string            `json:"warnings,omitempty"`
	SubmissionNumber string              `json:"submissionNumber,omitempty"`
	DateSigned       string              `json:"dateSigned,omitempty"`
	TransactionID    string              `json:"transactionId,omitempty"`
	FormSHA256       string              `json:"formSha256,omitempty"`
	EnvelopeSHA256   string              `json:"envelopeSha256,omitempty"`
	FormXML          string              `json:"formXml,omitempty"`
	EnvelopeXML      string              `json:"envelopeXml,omitempty"`
	RedactedFields   []string            `json:"redactedFields,omitempty"`
}

func (a *App) handlePreview(w http.ResponseWriter, r *http.Request) {
	now := a.now().UTC()
	filing, _, err := a.filingFromRequest(r)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid filing JSON", []string{err.Error()})
		return
	}

	prepared, validationErrs, err := PrepareFiling(filing, now)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "could not prepare filing", []string{err.Error()})
		return
	}
	missing := a.creds.missingForSubmit(a.cfg)
	reason := "preview generated"
	if len(validationErrs) > 0 {
		reason = "preview blocked by validation: " + strings.Join(validationErrs, "; ")
	}
	if err := a.audit.Append(AuditEvent{
		Action:           "preview",
		Outcome:          outcomeForValidation(validationErrs),
		Reason:           truncate(reason, 1000),
		TransactionID:    prepared.TransactionID,
		SubmissionNumber: prepared.SubmissionNumber,
		RemoteAddr:       r.RemoteAddr,
		Missing:          missingCredentialNames(missing),
	}); err != nil {
		writeAPIError(w, http.StatusInternalServerError, "audit log is not writable; refusing to return an unaudited preview", []string{err.Error()})
		return
	}

	resp := previewResponse{
		OK:               len(validationErrs) == 0,
		Errors:           validationErrs,
		MissingForSubmit: missing,
		Warnings:         a.warnings(prepared.Filing),
		SubmissionNumber: prepared.SubmissionNumber,
		DateSigned:       prepared.DateSigned,
		TransactionID:    prepared.TransactionID,
		RedactedFields:   []string{"FormSubmission/FormHeader/CompanyAuthenticationCode", "GovTalkMessage/Header/SenderDetails/IDAuthentication/SenderID", "GovTalkMessage/Header/SenderDetails/IDAuthentication/Authentication/Value"},
	}
	if len(validationErrs) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, resp)
		return
	}

	packageRef := a.creds.PackageReference
	if packageRef == "" {
		packageRef = previewPackageReference
		resp.Warnings = append(resp.Warnings, "Package reference is not configured. The preview shows the placeholder REQUIRED; submit will fail closed until CH_PACKAGE_REFERENCE (or gateway.packageReference) is set.")
	}
	formXML, err := BuildFormXML(prepared.Filing, prepared.DateSigned, prepared.SubmissionNumber, packageRef, previewAuthCode, a.cfg.Gateway.FormIdentifier)
	if err != nil {
		resp.OK = false
		resp.Errors = []string{err.Error()}
		writeJSON(w, http.StatusUnprocessableEntity, resp)
		return
	}
	envelopeXML, err := BuildPreviewEnvelope(formXML, a.cfg.Gateway.Class, prepared.TransactionID, a.cfg.Gateway.SenderEmail, a.cfg.Gateway.GatewayTest)
	if err != nil {
		resp.OK = false
		resp.Errors = []string{err.Error()}
		writeJSON(w, http.StatusInternalServerError, resp)
		return
	}
	resp.FormXML = string(formXML)
	resp.EnvelopeXML = string(envelopeXML)
	resp.FormSHA256 = sha256Hex(formXML)
	resp.EnvelopeSHA256 = sha256Hex(envelopeXML)
	writeJSON(w, http.StatusOK, resp)
}

type submitResponse struct {
	OK               bool                `json:"ok"`
	Outcome          string              `json:"outcome"`
	SubmissionNumber string              `json:"submissionNumber"`
	TransactionID    string              `json:"transactionId"`
	PayloadSHA256    string              `json:"payloadSha256"`
	HTTPStatus       int                 `json:"httpStatus,omitempty"`
	GatewayTimestamp string              `json:"gatewayTimestamp,omitempty"`
	Errors           []GovTalkError      `json:"gatewayErrors,omitempty"`
	Error            string              `json:"error,omitempty"`
	AuditID          string              `json:"auditId,omitempty"`
	Missing          []MissingCredential `json:"missingCredentials,omitempty"`
}

func (a *App) handleSubmit(w http.ResponseWriter, r *http.Request) {
	now := a.now().UTC()
	filing, _, err := a.filingFromRequest(r)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid filing JSON", []string{err.Error()})
		return
	}
	prepared, validationErrs, err := PrepareFiling(filing, now)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "could not prepare filing", []string{err.Error()})
		return
	}
	if len(validationErrs) > 0 {
		ev := AuditEvent{
			Action:           "submit",
			Outcome:          "blocked",
			Reason:           truncate("validation failed: "+strings.Join(validationErrs, "; "), 1000),
			TransactionID:    prepared.TransactionID,
			SubmissionNumber: prepared.SubmissionNumber,
			RemoteAddr:       r.RemoteAddr,
		}
		var auditErr error
		ev, auditErr = a.audit.AppendEvent(ev)
		if auditErr != nil {
			writeAPIError(w, http.StatusInternalServerError, "audit log is not writable; refusing to continue an unaudited submission", []string{auditErr.Error()})
			return
		}
		writeJSON(w, http.StatusUnprocessableEntity, submitResponse{
			OK:               false,
			Outcome:          "blocked",
			SubmissionNumber: prepared.SubmissionNumber,
			TransactionID:    prepared.TransactionID,
			Error:            "validation failed",
			AuditID:          ev.ID,
		})
		return
	}
	missing := a.creds.missingForSubmit(a.cfg)
	if len(missing) > 0 {
		ev := AuditEvent{
			Action:           "submit",
			Outcome:          "blocked",
			Reason:           "missing required credential/config: " + strings.Join(missingCredentialNames(missing), ", "),
			TransactionID:    prepared.TransactionID,
			SubmissionNumber: prepared.SubmissionNumber,
			RemoteAddr:       r.RemoteAddr,
			Missing:          missingCredentialNames(missing),
		}
		var auditErr error
		ev, auditErr = a.audit.AppendEvent(ev)
		if auditErr != nil {
			writeAPIError(w, http.StatusInternalServerError, "audit log is not writable; refusing to transmit an unaudited submission", []string{auditErr.Error()})
			return
		}
		writeJSON(w, http.StatusServiceUnavailable, submitResponse{
			OK:               false,
			Outcome:          "blocked",
			SubmissionNumber: prepared.SubmissionNumber,
			TransactionID:    prepared.TransactionID,
			Error:            "missing required credential/config; nothing was transmitted",
			Missing:          missing,
			AuditID:          ev.ID,
		})
		return
	}

	formXML, err := BuildFormXML(prepared.Filing, prepared.DateSigned, prepared.SubmissionNumber, a.creds.PackageReference, a.creds.CompanyAuthCode, a.cfg.Gateway.FormIdentifier)
	if err != nil {
		writeAPIError(w, http.StatusUnprocessableEntity, "could not build FormSubmission payload", []string{err.Error()})
		return
	}
	envelopeXML, err := BuildSubmitEnvelope(formXML, a.cfg.Gateway.Class, prepared.TransactionID, a.creds.PresenterID, a.creds.PresenterAuthCode, a.cfg.Gateway.SenderEmail, a.cfg.Gateway.GatewayTest)
	if err != nil {
		writeAPIError(w, http.StatusUnprocessableEntity, "could not build GovTalk envelope", []string{err.Error()})
		return
	}
	payloadHash := sha256Hex(envelopeXML)

	startEvent := AuditEvent{
		Action:           "submit",
		Outcome:          "transmitting",
		Reason:           "gateway transmission started",
		TransactionID:    prepared.TransactionID,
		SubmissionNumber: prepared.SubmissionNumber,
		PayloadSHA256:    payloadHash,
		GatewayURL:       a.cfg.Gateway.URL,
		GatewayTest:      a.cfg.Gateway.GatewayTest,
		RemoteAddr:       r.RemoteAddr,
	}
	if _, err := a.audit.AppendEvent(startEvent); err != nil {
		writeAPIError(w, http.StatusInternalServerError, "audit log is not writable; refusing to transmit an unaudited submission", []string{err.Error()})
		return
	}
	a.setLastSubmission(prepared.SubmissionNumber)

	ctx := r.Context()
	start := time.Now()
	result, gatewayErr := a.gateway.Post(ctx, envelopeXML)
	duration := time.Since(start).Milliseconds()

	resp := submitResponse{
		SubmissionNumber: prepared.SubmissionNumber,
		TransactionID:    prepared.TransactionID,
		PayloadSHA256:    payloadHash,
	}
	if result != nil {
		resp.HTTPStatus = result.HTTPStatus
		resp.GatewayTimestamp = result.GatewayTimestamp
		resp.Errors = result.Errors
	}

	endEvent := AuditEvent{
		Action:           "submit",
		Outcome:          "error",
		TransactionID:    prepared.TransactionID,
		SubmissionNumber: prepared.SubmissionNumber,
		PayloadSHA256:    payloadHash,
		GatewayURL:       a.cfg.Gateway.URL,
		GatewayTest:      a.cfg.Gateway.GatewayTest,
		HTTPStatus:       resp.HTTPStatus,
		DurationMS:       duration,
		RemoteAddr:       r.RemoteAddr,
	}
	if gatewayErr != nil {
		resp.OK = false
		resp.Outcome = "error"
		resp.Error = gatewayErr.Error()
		endEvent.Reason = truncate(gatewayErr.Error(), 1000)
	} else if result.HasGovTalkErrors() || result.HTTPStatus < 200 || result.HTTPStatus >= 300 {
		resp.OK = false
		resp.Outcome = "rejected"
		resp.Error = result.ErrorSummary()
		endEvent.Outcome = "rejected"
		endEvent.Reason = truncate(result.ErrorSummary(), 1000)
	} else {
		resp.OK = true
		resp.Outcome = "acknowledged"
		endEvent.Outcome = "acknowledged"
		endEvent.Reason = "gateway acknowledged receipt; filing processing continues asynchronously; poll status using the submission number"
	}
	ev, auditErr := a.audit.AppendEvent(endEvent)
	if auditErr != nil {
		log.Printf("audit append failed after gateway transmission: %v", auditErr)
	} else {
		resp.AuditID = ev.ID
	}

	if gatewayErr != nil {
		writeJSON(w, http.StatusBadGateway, resp)
		return
	}
	if !resp.OK {
		writeJSON(w, http.StatusBadGateway, resp)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

type statusResponse struct {
	OK                 bool                `json:"ok"`
	SubmissionNumber   string              `json:"submissionNumber,omitempty"`
	CompanyNumber      string              `json:"companyNumber,omitempty"`
	TransactionID      string              `json:"transactionId,omitempty"`
	HTTPStatus         int                 `json:"httpStatus,omitempty"`
	GatewayTimestamp   string              `json:"gatewayTimestamp,omitempty"`
	SubmissionStatuses []SubmissionStatus  `json:"submissionStatuses,omitempty"`
	Errors             []GovTalkError      `json:"gatewayErrors,omitempty"`
	Error              string              `json:"error,omitempty"`
	RawXML             string              `json:"rawXml,omitempty"`
	Missing            []MissingCredential `json:"missingCredentials,omitempty"`
}

func (a *App) handleStatus(w http.ResponseWriter, r *http.Request) {
	missing := a.creds.missingForStatus()
	if len(missing) > 0 {
		_ = a.audit.Append(AuditEvent{
			Action:     "status",
			Outcome:    "blocked",
			Reason:     "missing required presenter credential: " + strings.Join(missingCredentialNames(missing), ", "),
			RemoteAddr: r.RemoteAddr,
			Missing:    missingCredentialNames(missing),
		})
		writeJSON(w, http.StatusServiceUnavailable, statusResponse{
			OK:      false,
			Error:   "presenter credentials are required to poll status; nothing was transmitted",
			Missing: missing,
		})
		return
	}
	submissionNumber := strings.TrimSpace(r.URL.Query().Get("submissionNumber"))
	if submissionNumber == "" {
		submissionNumber = a.getLastSubmission()
	}
	if submissionNumber == "" {
		submissionNumber = strings.TrimSpace(r.URL.Query().Get("companyNumber"))
	}
	if submissionNumber == "" {
		// Fall back to the reviewed company number, which the schema permits
		// for a company-wide poll.
		submissionNumber = a.cfg.Filing.Company.Number
	}
	if submissionNumber != "" && !submissionNoRE.MatchString(submissionNumber) && !companyNumberRE.MatchString(submissionNumber) {
		writeAPIError(w, http.StatusBadRequest, "invalid submission number", []string{"submissionNumber must be exactly 6 alphanumeric characters, or companyNumber must be 8 digits"})
		return
	}

	txn, err := randomStatusTransactionID()
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "could not generate transaction ID", []string{err.Error()})
		return
	}
	bodySubmission := ""
	bodyCompany := ""
	if companyNumberRE.MatchString(submissionNumber) {
		bodyCompany = submissionNumber
	} else {
		bodySubmission = submissionNumber
	}
	envelope, err := BuildStatusEnvelope(bodySubmission, bodyCompany, a.creds.PresenterID, a.creds.PresenterAuthCode, a.cfg.Gateway.SenderEmail, txn, a.cfg.Gateway.GatewayTest)
	if err != nil {
		writeAPIError(w, http.StatusUnprocessableEntity, "could not build status request", []string{err.Error()})
		return
	}

	start := time.Now()
	result, gatewayErr := a.gateway.Post(r.Context(), envelope)
	duration := time.Since(start).Milliseconds()
	resp := statusResponse{SubmissionNumber: bodySubmission, CompanyNumber: bodyCompany, TransactionID: txn}
	if result != nil {
		resp.HTTPStatus = result.HTTPStatus
		resp.GatewayTimestamp = result.GatewayTimestamp
		resp.SubmissionStatuses = result.SubmissionStatuses
		resp.Errors = result.Errors
		resp.RawXML = result.RawXML
	}
	ev := AuditEvent{
		Action:           "status",
		Outcome:          "success",
		TransactionID:    txn,
		SubmissionNumber: submissionNumber,
		GatewayURL:       a.cfg.Gateway.URL,
		GatewayTest:      a.cfg.Gateway.GatewayTest,
		HTTPStatus:       resp.HTTPStatus,
		DurationMS:       duration,
		RemoteAddr:       r.RemoteAddr,
	}
	if gatewayErr != nil {
		resp.OK = false
		resp.Error = gatewayErr.Error()
		ev.Outcome = "error"
		ev.Reason = truncate(gatewayErr.Error(), 1000)
	} else if result.HasGovTalkErrors() || result.HTTPStatus < 200 || result.HTTPStatus >= 300 {
		resp.OK = false
		resp.Error = result.ErrorSummary()
		ev.Outcome = "rejected"
		ev.Reason = truncate(result.ErrorSummary(), 1000)
	} else {
		resp.OK = true
		ev.Reason = "status response received"
	}
	if err := a.audit.Append(ev); err != nil {
		log.Printf("audit append failed for status poll: %v", err)
	}

	if gatewayErr != nil {
		writeJSON(w, http.StatusBadGateway, resp)
		return
	}
	if !resp.OK {
		writeJSON(w, http.StatusBadGateway, resp)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (a *App) handleAudit(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if v := strings.TrimSpace(r.URL.Query().Get("limit")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, "invalid limit", []string{"limit must be an integer"})
			return
		}
		limit = n
	}
	events, err := a.audit.Tail(limit)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "could not read audit log", []string{err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events, "path": a.audit.Path()})
}

type healthResponse struct {
	Status           string              `json:"status"`
	Version          string              `json:"version"`
	Time             time.Time           `json:"time"`
	UptimeSeconds    int64               `json:"uptimeSeconds"`
	Company          companyHealth       `json:"company"`
	Gateway          gatewayHealth       `json:"gateway"`
	Credentials      CredentialStatus    `json:"credentials"`
	MissingForSubmit []MissingCredential `json:"missingForSubmit,omitempty"`
	MissingForStatus []MissingCredential `json:"missingForStatus,omitempty"`
	Audit            auditHealth         `json:"audit"`
	ReadyToSubmit    bool                `json:"readyToSubmit"`
	ReadyToPoll      bool                `json:"readyToPoll"`
	Warnings         []string            `json:"warnings,omitempty"`
}

type companyHealth struct {
	Name   string `json:"name"`
	Number string `json:"number"`
}

type gatewayHealth struct {
	URL         string `json:"url"`
	GatewayTest bool   `json:"gatewayTest"`
}

type auditHealth struct {
	Path     string `json:"path"`
	Writable bool   `json:"writable"`
}

func (a *App) handleHealth(w http.ResponseWriter, r *http.Request) {
	now := a.now().UTC()
	missingSubmit := a.creds.missingForSubmit(a.cfg)
	missingStatus := a.creds.missingForStatus()
	writable := a.audit.Writable()
	resp := healthResponse{
		Status:        "ok",
		Version:       a.version,
		Time:          now,
		UptimeSeconds: int64(now.Sub(a.startedAt).Seconds()),
		Company: companyHealth{
			Name:   a.cfg.Filing.Company.Name,
			Number: a.cfg.Filing.Company.Number,
		},
		Gateway: gatewayHealth{
			URL:         a.cfg.Gateway.URL,
			GatewayTest: a.cfg.Gateway.GatewayTest,
		},
		Credentials:      a.creds.status(),
		MissingForSubmit: missingSubmit,
		MissingForStatus: missingStatus,
		Audit: auditHealth{
			Path:     a.audit.Path(),
			Writable: writable,
		},
		ReadyToSubmit: len(missingSubmit) == 0 && writable,
		ReadyToPoll:   len(missingStatus) == 0 && writable,
		Warnings:      a.warnings(a.cfg.Filing),
	}
	status := http.StatusOK
	if !writable {
		resp.Status = "unhealthy"
		status = http.StatusServiceUnavailable
	} else if len(missingSubmit) > 0 {
		resp.Status = "degraded"
	}
	writeJSON(w, status, resp)
}

func (a *App) filingFromRequest(r *http.Request) (Filing, bool, error) {
	if r.Body == nil || r.ContentLength == 0 {
		return a.cfg.Filing, false, nil
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxRequestBody))
	dec.DisallowUnknownFields()
	var f Filing
	if err := dec.Decode(&f); err != nil {
		return Filing{}, false, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return Filing{}, false, errors.New("trailing JSON content")
		}
		return Filing{}, false, err
	}
	return f, true, nil
}

func (a *App) warnings(f Filing) []string {
	var warnings []string
	if !a.cfg.Gateway.GatewayTest {
		warnings = append(warnings, "GatewayTest is disabled: submissions will be sent to the LIVE Companies House service.")
	}
	if a.creds.PackageReference == "" {
		warnings = append(warnings, "Package reference is not configured (CH_PACKAGE_REFERENCE or gateway.packageReference). Submission will fail closed.")
	}
	if a.creds.PresenterID == "" || a.creds.PresenterAuthCode == "" {
		warnings = append(warnings, "Presenter credentials are not configured (CH_PRESENTER_ID and CH_PRESENTER_AUTH_CODE). Submission and status polling will fail closed.")
	}
	warnings = append(warnings, "CS01 v1.3 has no PSC or director-appointment fields. PSC/director data shown in the review UI is register context only and is not transmitted. The registered office is also review context only; use AD01 to change it.")
	if f.Company.RegisteredEmail != "" {
		warnings = append(warnings, "The registered email address is transmitted in the CS01 RegisteredEmailAddress element.")
	}
	return warnings
}

func (a *App) setLastSubmission(n string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.lastSubmission = n
}

func (a *App) getLastSubmission() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.lastSubmission
}

func outcomeForValidation(errs []string) string {
	if len(errs) > 0 {
		return "blocked"
	}
	return "success"
}

func missingCredentialNames(missing []MissingCredential) []string {
	out := make([]string, 0, len(missing))
	for _, m := range missing {
		out = append(out, m.Name)
	}
	return out
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=UTF-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeAPIError(w http.ResponseWriter, status int, msg string, details []string) {
	writeJSON(w, status, map[string]any{
		"error":   msg,
		"details": details,
	})
}
