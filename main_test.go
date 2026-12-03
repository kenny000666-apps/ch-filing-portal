package main

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kenny000666-apps/ch-filing-portal/config"
	"github.com/kenny000666-apps/ch-filing-portal/internal/audit"
	"github.com/kenny000666-apps/ch-filing-portal/internal/filing"
)

const (
	testAuthCode    = "ABC123"
	testPresenterID = "PRESENTER1"
	testPresenter   = "AUTHCODE1"
	testPackageRef  = "9999"
)

type unlimitedZero struct{}

func (unlimitedZero) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 0
	}
	return len(p), nil
}

func fixedNow() time.Time {
	return time.Date(2026, time.December, 3, 10, 0, 0, 0, time.UTC)
}

type gatewayCapture struct {
	mu       sync.Mutex
	count    int
	body     []byte
	status   int
	response string
}

func (g *gatewayCapture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	g.mu.Lock()
	g.count++
	g.body = body
	status := g.status
	response := g.response
	g.mu.Unlock()
	if status == 0 {
		status = http.StatusOK
	}
	if response == "" {
		response = `<GovTalkMessage><Header><MessageDetails><Qualifier>acknowledgement</Qualifier></MessageDetails></Header></GovTalkMessage>`
	}
	w.Header().Set("Content-Type", "text/xml; charset=UTF-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, response)
}

func (g *gatewayCapture) setResponse(status int, response string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.status = status
	g.response = response
}

func (g *gatewayCapture) snapshot() (int, []byte) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.count, append([]byte(nil), g.body...)
}

type harness struct {
	app     *app
	mux     http.Handler
	env     map[string]string
	audit   *bytes.Buffer
	gateway *gatewayCapture
	cfg     config.File
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	cfg, err := config.Default()
	if err != nil {
		t.Fatalf("config.Default(): %v", err)
	}
	gateway := &gatewayCapture{}
	gatewayServer := httptest.NewServer(gateway)
	t.Cleanup(gatewayServer.Close)

	env := map[string]string{
		filing.EnvAuthCode:          testAuthCode,
		filing.EnvPresenterID:       testPresenterID,
		filing.EnvPresenterAuthCode: testPresenter,
		"CH_PACKAGE_REFERENCE":      testPackageRef,
		"CH_GATEWAY_URL":            gatewayServer.URL,
	}
	var auditBuf bytes.Buffer
	auditLogger := audit.NewWithClock(&auditBuf, fixedNow)
	submitter := filing.NewSubmitter(gatewayServer.URL)
	a, err := newApp(cfg, func(key string) string { return env[key] }, auditLogger, submitter, fixedNow, unlimitedZero{})
	if err != nil {
		t.Fatalf("newApp(): %v", err)
	}
	return &harness{
		app:     a,
		mux:     a.routes(),
		env:     env,
		audit:   &auditBuf,
		gateway: gateway,
		cfg:     cfg,
	}
}

func (h *harness) request(t *testing.T, method, target string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal payload: %v", err)
		}
		body = bytes.NewReader(data)
	}
	req := httptest.NewRequest(method, target, body)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, req)
	return rec
}

func configPayload(t *testing.T) config.Filing {
	t.Helper()
	cfg, err := config.Default()
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Filing
}

func readyPayload(t *testing.T) config.Filing {
	t.Helper()
	f := configPayload(t)
	f.StatementOfCapital.Shares[0].PrescribedParticulars = "Ordinary shares with full voting, dividend and capital rights."
	return f
}

func TestHealthz(t *testing.T) {
	h := newHarness(t)
	rec := h.request(t, http.MethodGet, "http://example.test/healthz", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != "ok" {
		t.Fatalf("body = %q, want ok", got)
	}
}

func TestSecurityHeaders(t *testing.T) {
	h := newHarness(t)
	rec := h.request(t, http.MethodGet, "http://example.test/", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'self'") {
		t.Errorf("CSP = %q", got)
	}
	if got := rec.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Errorf("X-Frame-Options = %q", got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
}

func TestIndexAndStaticAssetsNeverContainCredentials(t *testing.T) {
	h := newHarness(t)
	const (
		companySecret   = "SENTINEL_COMPANY_AUTH_9"
		presenterSecret = "SENTINEL_PRESENTER_ID_8"
		authSecret      = "SENTINEL_PRESENTER_AUTH_7"
	)
	h.env[filing.EnvAuthCode] = companySecret
	h.env[filing.EnvPresenterID] = presenterSecret
	h.env[filing.EnvPresenterAuthCode] = authSecret

	for _, target := range []string{
		"http://example.test/",
		"http://example.test/static/app.js",
		"http://example.test/static/styles.css",
	} {
		rec := h.request(t, http.MethodGet, target, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d", target, rec.Code)
		}
		body := rec.Body.String()
		for _, secret := range []string{companySecret, presenterSecret, authSecret} {
			if strings.Contains(body, secret) {
				t.Errorf("%s contains credential %q", target, secret)
			}
		}
	}
}

func TestCS01ReturnsEditablePayloadFromConfig(t *testing.T) {
	h := newHarness(t)
	rec := h.request(t, http.MethodGet, "http://example.test/api/cs01", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q", ct)
	}
	var got config.Filing
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode JSON: %v", err)
	}
	if got.Company.Name != "MAKEMYIDEA LIMITED" || got.Company.Number != "15325837" {
		t.Errorf("company = %#v", got.Company)
	}
	if got.Company.ConfirmationDate != "2026-12-03" {
		t.Errorf("confirmation date = %q", got.Company.ConfirmationDate)
	}
	if len(got.PSC) != 1 || len(got.PSC[0].NaturesOfControl) != 3 {
		t.Errorf("PSC payload = %#v", got.PSC)
	}
	if len(got.Directors) != 1 {
		t.Errorf("directors = %#v", got.Directors)
	}
}

func TestPreviewReturnsExactDocumentWithoutTransmitting(t *testing.T) {
	h := newHarness(t)
	rec := h.request(t, http.MethodPost, "http://example.test/api/preview", readyPayload(t))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/xml") {
		t.Fatalf("Content-Type = %q", ct)
	}
	text := rec.Body.String()
	for _, want := range []string{
		"<GovTalkMessage",
		"<Class>ConfirmationStatement</Class>",
		"<CompanyNumber>15325837</CompanyNumber>",
		"<CompanyAuthenticationCode>" + testAuthCode + "</CompanyAuthenticationCode>",
		"<SenderID>" + md5HexForTest(testPresenterID) + "</SenderID>",
		"<Value>" + md5HexForTest(testPresenter) + "</Value>",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("preview missing %q", want)
		}
	}
	if placeholders := rec.Header().Get("X-CH-Placeholders"); placeholders != "" {
		t.Errorf("X-CH-Placeholders = %q, want empty", placeholders)
	}
	if count, _ := h.gateway.snapshot(); count != 0 {
		t.Errorf("preview transmitted %d requests, want 0", count)
	}

	logs := h.audit.String()
	if !strings.Contains(logs, "action=preview outcome=success") {
		t.Errorf("audit log missing preview success: %s", logs)
	}
	assertNoSecretsInLog(t, logs)
}

func TestPreviewRedactsCredentialsForBrowserView(t *testing.T) {
	h := newHarness(t)
	rec := h.request(t, http.MethodPost, "http://example.test/api/preview?redact=1", readyPayload(t))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	text := rec.Body.String()
	for _, secret := range []string{testAuthCode, testPresenterID, testPresenter, md5HexForTest(testPresenterID), md5HexForTest(testPresenter)} {
		if strings.Contains(text, secret) {
			t.Errorf("redacted preview contains %q", secret)
		}
	}
	if !strings.Contains(text, "[redacted]") {
		t.Error("redacted preview does not contain [redacted]")
	}
}

func TestPreviewWorksBeforeCredentialsAreConfigured(t *testing.T) {
	h := newHarness(t)
	delete(h.env, filing.EnvAuthCode)
	delete(h.env, filing.EnvPresenterID)
	delete(h.env, filing.EnvPresenterAuthCode)
	delete(h.env, "CH_PACKAGE_REFERENCE")

	rec := h.request(t, http.MethodPost, "http://example.test/api/preview", readyPayload(t))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	placeholders := rec.Header().Get("X-CH-Placeholders")
	for _, want := range []string{filing.EnvAuthCode, filing.EnvPresenterID, filing.EnvPresenterAuthCode} {
		if !strings.Contains(placeholders, want) {
			t.Errorf("placeholders %q missing %s", placeholders, want)
		}
	}
}

// TestSubmitFailsClosedWhenPresenterIDUnset is the explicit acceptance test:
// the HTTP submit endpoint must refuse, name CH_PRESENTER_ID, and send nothing.
func TestSubmitFailsClosedWhenPresenterIDUnset(t *testing.T) {
	h := newHarness(t)
	delete(h.env, filing.EnvPresenterID)

	rec := h.request(t, http.MethodPost, "http://example.test/api/submit", readyPayload(t))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, filing.EnvPresenterID) {
		t.Fatalf("response does not name CH_PRESENTER_ID: %s", body)
	}
	if count, _ := h.gateway.snapshot(); count != 0 {
		t.Fatalf("submit transmitted %d requests while CH_PRESENTER_ID was unset, want 0", count)
	}
	logs := h.audit.String()
	if !strings.Contains(logs, "action=submit outcome=failure") || !strings.Contains(logs, filing.EnvPresenterID) {
		t.Fatalf("audit log does not record the refusal: %s", logs)
	}
	assertNoSecretsInLog(t, logs)
}

func TestSubmitFailsClosedForEachMissingCredential(t *testing.T) {
	tests := []struct {
		name string
		key  string
	}{
		{"company auth code", filing.EnvAuthCode},
		{"presenter id", filing.EnvPresenterID},
		{"presenter auth code", filing.EnvPresenterAuthCode},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			delete(h.env, tt.key)
			rec := h.request(t, http.MethodPost, "http://example.test/api/submit", readyPayload(t))
			if rec.Code != http.StatusServiceUnavailable {
				t.Fatalf("status = %d, want 503", rec.Code)
			}
			if !strings.Contains(rec.Body.String(), tt.key) {
				t.Fatalf("response does not name %s: %s", tt.key, rec.Body.String())
			}
			if count, _ := h.gateway.snapshot(); count != 0 {
				t.Fatalf("gateway received %d requests, want 0", count)
			}
		})
	}
}

func TestSubmitTransmitsConfiguredDocument(t *testing.T) {
	h := newHarness(t)
	rec := h.request(t, http.MethodPost, "http://example.test/api/submit", readyPayload(t))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var result map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if result["outcome"] != "submitted" {
		t.Errorf("outcome = %#v", result["outcome"])
	}

	count, sent := h.gateway.snapshot()
	if count != 1 {
		t.Fatalf("gateway received %d requests, want 1", count)
	}
	text := string(sent)
	for _, want := range []string{
		"<Class>ConfirmationStatement</Class>",
		"<CompanyNumber>15325837</CompanyNumber>",
		"<CompanyAuthenticationCode>" + testAuthCode + "</CompanyAuthenticationCode>",
		"<SenderID>" + md5HexForTest(testPresenterID) + "</SenderID>",
		"<Value>" + md5HexForTest(testPresenter) + "</Value>",
		"<PrescribedParticulars>Ordinary shares with full voting, dividend and capital rights.</PrescribedParticulars>",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("transmitted document missing %q", want)
		}
	}

	logs := h.audit.String()
	if !strings.Contains(logs, "action=submit outcome=success") {
		t.Errorf("audit log missing submit success: %s", logs)
	}
	assertNoSecretsInLog(t, logs)
}

func TestSubmitRefusesPlaceholderPackageReference(t *testing.T) {
	h := newHarness(t)
	delete(h.env, "CH_PACKAGE_REFERENCE")

	rec := h.request(t, http.MethodPost, "http://example.test/api/submit", readyPayload(t))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "CH_PACKAGE_REFERENCE") {
		t.Fatalf("response does not name CH_PACKAGE_REFERENCE: %s", rec.Body.String())
	}
	if count, _ := h.gateway.snapshot(); count != 0 {
		t.Fatalf("gateway received %d requests, want 0", count)
	}
}

func TestSubmitRejectsUnfilledPayloadPlaceholder(t *testing.T) {
	h := newHarness(t)
	rec := h.request(t, http.MethodPost, "http://example.test/api/submit", configPayload(t))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "prescribedParticulars") {
		t.Fatalf("response does not name prescribedParticulars: %s", rec.Body.String())
	}
	if count, _ := h.gateway.snapshot(); count != 0 {
		t.Fatalf("gateway received %d requests, want 0", count)
	}
}

func TestSubmitReportsGatewayRejection(t *testing.T) {
	h := newHarness(t)
	h.gateway.setResponse(http.StatusBadRequest, `<GovTalkMessage><Qualifier>error</Qualifier></GovTalkMessage>`)

	rec := h.request(t, http.MethodPost, "http://example.test/api/submit", readyPayload(t))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502; body = %s", rec.Code, rec.Body.String())
	}
	var result map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if result["outcome"] != "rejected" {
		t.Errorf("outcome = %#v", result["outcome"])
	}
	if count, _ := h.gateway.snapshot(); count != 1 {
		t.Fatalf("gateway received %d requests, want 1", count)
	}
	logs := h.audit.String()
	if !strings.Contains(logs, "action=submit outcome=failure") || !strings.Contains(logs, "HTTP 400") {
		t.Errorf("audit log missing rejection: %s", logs)
	}
	assertNoSecretsInLog(t, logs)
}

func TestInvalidJSONIsRejected(t *testing.T) {
	h := newHarness(t)
	req := httptest.NewRequest(http.MethodPost, "http://example.test/api/preview", strings.NewReader(`{"bogus":1}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func assertNoSecretsInLog(t *testing.T, logs string) {
	t.Helper()
	for _, secret := range []string{testAuthCode, testPresenterID, testPresenter} {
		if strings.Contains(logs, secret) {
			t.Errorf("audit log leaked credential %q: %s", secret, logs)
		}
	}
}

// md5HexForTest mirrors the published TIS requirement (lower-case MD5 of the
// presenter values) independently of the implementation under test.
func md5HexForTest(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}
