package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

type capturedRequest struct {
	Body        []byte
	ContentType string
}

func testCredentials(cfg Config) Credentials {
	return Credentials{
		CompanyNumber:     cfg.Filing.Company.Number,
		CompanyAuthCode:   "AbCdEf",
		PresenterID:       "900000000001",
		PresenterAuthCode: "presenter-secret-xyz",
		PackageReference:  "0012",
	}
}

func newTestApp(t *testing.T, gatewayURL string, mutate func(*Config, *Credentials)) (*App, *httptest.Server) {
	t.Helper()
	cfg := loadTestConfig(t)
	creds := testCredentials(cfg)
	cfg.Audit.Path = filepath.Join(t.TempDir(), "audit.log")
	if mutate != nil {
		mutate(&cfg, &creds)
	}
	cfg.Gateway.URL = gatewayURL
	staticFS := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<!doctype html><title>test portal</title>")},
		"app.js":     &fstest.MapFile{Data: []byte("'use strict';")},
		"styles.css": &fstest.MapFile{Data: []byte("body{}")},
	}
	app := NewApp(cfg, creds, staticFS, "test")
	app.now = func() time.Time { return testNow }
	srv := httptest.NewServer(app.Routes())
	t.Cleanup(srv.Close)
	return app, srv
}

type gatewayStub struct {
	mu       sync.Mutex
	requests []capturedRequest
	server   *httptest.Server
}

func newGatewayStub(t *testing.T, status int, response string) *gatewayStub {
	t.Helper()
	stub := &gatewayStub{}
	stub.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		stub.mu.Lock()
		stub.requests = append(stub.requests, capturedRequest{Body: body, ContentType: r.Header.Get("Content-Type")})
		stub.mu.Unlock()
		w.Header().Set("Content-Type", "text/xml; charset=UTF-8")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(stub.server.Close)
	return stub
}

func (g *gatewayStub) Requests() []capturedRequest {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]capturedRequest(nil), g.requests...)
}

func doJSON(t *testing.T, method, url string, body any) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, b
}

func readAuditEvents(t *testing.T, path string) []AuditEvent {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	var events []AuditEvent
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var ev AuditEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("bad audit line %q: %v", line, err)
		}
		events = append(events, ev)
	}
	return events
}

const ackXML = `<?xml version="1.0" encoding="UTF-8"?>
<GovTalkMessage xmlns="http://www.govtalk.gov.uk/CM/envelope">
  <EnvelopeVersion>1.0</EnvelopeVersion>
  <Header>
    <MessageDetails>
      <Class>ConfirmationStatement</Class>
      <Qualifier>acknowledgement</Qualifier>
      <TransactionID>ABC123</TransactionID>
      <GatewayTimestamp>2026-12-03T12:00:00</GatewayTimestamp>
    </MessageDetails>
    <SenderDetails>
      <IDAuthentication>
        <SenderID></SenderID>
        <Authentication><Method></Method><Value></Value></Authentication>
      </IDAuthentication>
    </SenderDetails>
  </Header>
  <GovTalkDetails><Keys/></GovTalkDetails>
  <Body></Body>
</GovTalkMessage>`

const gatewayErrorXML = `<?xml version="1.0" encoding="UTF-8"?>
<GovTalkMessage xmlns="http://www.govtalk.gov.uk/CM/envelope">
  <EnvelopeVersion>1.0</EnvelopeVersion>
  <Header>
    <MessageDetails>
      <Class>ConfirmationStatement</Class>
      <Qualifier>error</Qualifier>
      <TransactionID>ABC123</TransactionID>
    </MessageDetails>
  </Header>
  <GovTalkDetails>
    <GovTalkErrors>
      <Error>
        <RaisedBy>CH_XML_Gateway</RaisedBy>
        <Number>100</Number>
        <Type>fatal</Type>
        <Text>Authentication failed</Text>
      </Error>
    </GovTalkErrors>
  </GovTalkDetails>
  <Body></Body>
</GovTalkMessage>`

const statusXML = `<?xml version="1.0" encoding="UTF-8"?>
<GovTalkMessage xmlns="http://www.govtalk.gov.uk/CM/envelope">
  <EnvelopeVersion>1.0</EnvelopeVersion>
  <Header>
    <MessageDetails>
      <Class>GetSubmissionStatus</Class>
      <Qualifier>response</Qualifier>
      <TransactionID>ABC123</TransactionID>
      <GatewayTimestamp>2026-12-03T12:01:00</GatewayTimestamp>
    </MessageDetails>
  </Header>
  <GovTalkDetails><Keys/></GovTalkDetails>
  <Body>
    <SubmissionStatus xmlns="http://xmlgw.companieshouse.gov.uk">
      <Status>
        <SubmissionNumber>ABC123</SubmissionNumber>
        <StatusCode>ACCEPT</StatusCode>
        <CompanyNumber>15325837</CompanyNumber>
        <Examiner><Telephone>0123456789</Telephone><Comment>Accepted submission</Comment></Examiner>
      </Status>
      <Status>
        <SubmissionNumber>ABC123</SubmissionNumber>
        <StatusCode>REJECT</StatusCode>
        <CompanyNumber>15325837</CompanyNumber>
        <Rejections>
          <Reject><RejectCode>999</RejectCode><Description>Example rejection</Description><InstanceNumber>1</InstanceNumber></Reject>
        </Rejections>
      </Status>
    </SubmissionStatus>
  </Body>
</GovTalkMessage>`

func TestPreviewRedactsCredentialsAndAudits(t *testing.T) {
	app, srv := newTestApp(t, "http://127.0.0.1:1", nil)
	resp, body := doJSON(t, http.MethodGet, srv.URL+"/api/preview", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	text := string(body)
	for _, secret := range []string{"AbCdEf", "900000000001", "presenter-secret-xyz", md5Hex("900000000001"), md5Hex("presenter-secret-xyz")} {
		if strings.Contains(text, secret) {
			t.Fatalf("preview response leaked secret %q: %s", secret, text)
		}
	}
	for _, want := range []string{`"ok": true`, "REDACTED", `"submissionNumber"`, `"envelopeXml"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("preview response missing %q: %s", want, text)
		}
	}
	events := readAuditEvents(t, app.audit.Path())
	if len(events) != 1 || events[0].Action != "preview" || events[0].Outcome != "success" {
		t.Fatalf("unexpected audit events: %+v", events)
	}
	auditRaw, _ := os.ReadFile(app.audit.Path())
	for _, secret := range []string{"AbCdEf", "900000000001", "presenter-secret-xyz", md5Hex("900000000001")} {
		if strings.Contains(string(auditRaw), secret) {
			t.Fatalf("audit log leaked secret %q: %s", secret, auditRaw)
		}
	}
}

func TestSubmitFailsClosedWithoutPresenterCredentials(t *testing.T) {
	stub := newGatewayStub(t, http.StatusOK, ackXML)
	app, srv := newTestApp(t, stub.server.URL, func(cfg *Config, creds *Credentials) {
		creds.PresenterID = ""
		creds.PresenterAuthCode = ""
	})
	resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/submit", app.cfg.Filing)
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	text := string(body)
	for _, want := range []string{"CH_PRESENTER_ID", "CH_PRESENTER_AUTH_CODE", "nothing was transmitted"} {
		if !strings.Contains(text, want) {
			t.Fatalf("response missing %q: %s", want, text)
		}
	}
	if len(stub.Requests()) != 0 {
		t.Fatal("gateway must not be called when presenter credentials are absent")
	}
	events := readAuditEvents(t, app.audit.Path())
	if len(events) != 1 || events[0].Action != "submit" || events[0].Outcome != "blocked" {
		t.Fatalf("unexpected audit events: %+v", events)
	}
	auditRaw, _ := os.ReadFile(app.audit.Path())
	for _, secret := range []string{"AbCdEf", "presenter-secret-xyz"} {
		if strings.Contains(string(auditRaw), secret) {
			t.Fatalf("audit log leaked secret %q", secret)
		}
	}
}

func TestSubmitFailsClosedWithoutPackageReference(t *testing.T) {
	stub := newGatewayStub(t, http.StatusOK, ackXML)
	app, srv := newTestApp(t, stub.server.URL, func(cfg *Config, creds *Credentials) {
		creds.PackageReference = ""
		cfg.Gateway.PackageReference = ""
	})
	resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/submit", app.cfg.Filing)
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), "CH_PACKAGE_REFERENCE") {
		t.Fatalf("response should name CH_PACKAGE_REFERENCE: %s", body)
	}
	if len(stub.Requests()) != 0 {
		t.Fatal("gateway must not be called when the package reference is absent")
	}
}

func TestSubmitSuccessTransmitsExactEnvelopeAndAudits(t *testing.T) {
	stub := newGatewayStub(t, http.StatusOK, ackXML)
	app, srv := newTestApp(t, stub.server.URL, nil)
	resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/submit", app.cfg.Filing)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	var out submitResponse
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK || out.Outcome != "acknowledged" || out.AuditID == "" || len(out.SubmissionNumber) != 6 {
		t.Fatalf("unexpected submit response: %+v", out)
	}
	reqs := stub.Requests()
	if len(reqs) != 1 {
		t.Fatalf("gateway requests = %d", len(reqs))
	}
	req := reqs[0]
	text := string(req.Body)
	for _, want := range []string{
		`<CompanyAuthenticationCode>AbCdEf</CompanyAuthenticationCode>`,
		`<SenderID>` + md5Hex("900000000001") + `</SenderID>`,
		`<Method>clear</Method>`,
		`<Value>` + md5Hex("presenter-secret-xyz") + `</Value>`,
		`<Class>ConfirmationStatement</Class>`,
		`<Qualifier>request</Qualifier>`,
		`<GatewayTest>1</GatewayTest>`,
		`<FormSubmission xmlns="http://xmlgw.companieshouse.gov.uk/Header"`,
		`<ConfirmationStatement xmlns="http://xmlgw.companieshouse.gov.uk"`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("gateway request missing %q:\n%s", want, text)
		}
	}
	if req.ContentType != "text/xml; charset=UTF-8" {
		t.Fatalf("content type = %q", req.ContentType)
	}
	if app.getLastSubmission() != out.SubmissionNumber {
		t.Fatalf("last submission = %q, response = %q", app.getLastSubmission(), out.SubmissionNumber)
	}
	for _, secret := range []string{"AbCdEf", "900000000001", "presenter-secret-xyz", md5Hex("presenter-secret-xyz")} {
		if strings.Contains(string(body), secret) {
			t.Fatalf("submit response leaked secret %q: %s", secret, body)
		}
	}
	events := readAuditEvents(t, app.audit.Path())
	var sawTransmitting, sawAcknowledged bool
	for _, ev := range events {
		if ev.Action != "submit" {
			continue
		}
		if ev.Outcome == "transmitting" {
			sawTransmitting = true
			if ev.PayloadSHA256 == "" {
				t.Fatal("transmitting audit event missing payload hash")
			}
		}
		if ev.Outcome == "acknowledged" {
			sawAcknowledged = true
		}
	}
	if !sawTransmitting || !sawAcknowledged {
		t.Fatalf("missing audit outcomes: %+v", events)
	}
	auditRaw, _ := os.ReadFile(app.audit.Path())
	for _, secret := range []string{"AbCdEf", "900000000001", "presenter-secret-xyz", md5Hex("presenter-secret-xyz")} {
		if strings.Contains(string(auditRaw), secret) {
			t.Fatalf("audit log leaked secret %q", secret)
		}
	}
}

func TestSubmitGatewayRejection(t *testing.T) {
	stub := newGatewayStub(t, http.StatusOK, gatewayErrorXML)
	app, srv := newTestApp(t, stub.server.URL, nil)
	resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/submit", app.cfg.Filing)
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), "Authentication failed") || !strings.Contains(string(body), `"outcome": "rejected"`) {
		t.Fatalf("unexpected rejection response: %s", body)
	}
	events := readAuditEvents(t, app.audit.Path())
	found := false
	for _, ev := range events {
		if ev.Action == "submit" && ev.Outcome == "rejected" && strings.Contains(ev.Reason, "Authentication failed") {
			found = true
		}
	}
	if !found {
		t.Fatalf("rejection was not audited: %+v", events)
	}
}

func TestStatusPollParsesResponseAndAudits(t *testing.T) {
	stub := newGatewayStub(t, http.StatusOK, statusXML)
	app, srv := newTestApp(t, stub.server.URL, nil)
	resp, body := doJSON(t, http.MethodGet, srv.URL+"/api/status?submissionNumber=ABC123", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	var out statusResponse
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK || len(out.SubmissionStatuses) != 2 {
		t.Fatalf("unexpected status response: %+v", out)
	}
	if out.SubmissionStatuses[0].StatusCode != "ACCEPT" || out.SubmissionStatuses[1].StatusCode != "REJECT" {
		t.Fatalf("unexpected statuses: %+v", out.SubmissionStatuses)
	}
	if len(out.SubmissionStatuses[1].Rejections) != 1 || out.SubmissionStatuses[1].Rejections[0].Description != "Example rejection" {
		t.Fatalf("unexpected rejection: %+v", out.SubmissionStatuses[1].Rejections)
	}
	reqs := stub.Requests()
	if len(reqs) != 1 {
		t.Fatalf("gateway requests = %d", len(reqs))
	}
	text := string(reqs[0].Body)
	for _, want := range []string{
		`<Class>GetSubmissionStatus</Class>`,
		`<SubmissionNumber>ABC123</SubmissionNumber>`,
		`<PresenterID>900000000001</PresenterID>`,
		`<SenderID>` + md5Hex("900000000001") + `</SenderID>`,
		`<Value>` + md5Hex("presenter-secret-xyz") + `</Value>`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("status request missing %q:\n%s", want, text)
		}
	}
	for _, secret := range []string{"presenter-secret-xyz", md5Hex("presenter-secret-xyz")} {
		if strings.Contains(string(body), secret) {
			t.Fatalf("status response leaked secret %q", secret)
		}
	}
	events := readAuditEvents(t, app.audit.Path())
	if len(events) != 1 || events[0].Action != "status" || events[0].Outcome != "success" {
		t.Fatalf("unexpected audit events: %+v", events)
	}
}

func TestStatusFailsClosedWithoutPresenterCredentials(t *testing.T) {
	stub := newGatewayStub(t, http.StatusOK, statusXML)
	_, srv := newTestApp(t, stub.server.URL, func(cfg *Config, creds *Credentials) {
		creds.PresenterID = ""
		creds.PresenterAuthCode = ""
	})
	resp, body := doJSON(t, http.MethodGet, srv.URL+"/api/status?submissionNumber=ABC123", nil)
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), "CH_PRESENTER_ID") {
		t.Fatalf("response should name CH_PRESENTER_ID: %s", body)
	}
	if len(stub.Requests()) != 0 {
		t.Fatal("gateway must not be called without presenter credentials")
	}
}

func TestHealthAndConfigDoNotLeakSecrets(t *testing.T) {
	app, srv := newTestApp(t, "http://127.0.0.1:1", nil)

	resp, body := doJSON(t, http.MethodGet, srv.URL+"/healthz", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status = %d body=%s", resp.StatusCode, body)
	}
	var health healthResponse
	if err := json.Unmarshal(body, &health); err != nil {
		t.Fatal(err)
	}
	if !health.ReadyToSubmit || !health.ReadyToPoll || !health.Audit.Writable {
		t.Fatalf("unexpected health: %+v", health)
	}
	for _, secret := range []string{"AbCdEf", "900000000001", "presenter-secret-xyz"} {
		if strings.Contains(string(body), secret) {
			t.Fatalf("health leaked secret %q", secret)
		}
	}

	resp, body = doJSON(t, http.MethodGet, srv.URL+"/api/config", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("config status = %d body=%s", resp.StatusCode, body)
	}
	for _, secret := range []string{"AbCdEf", "900000000001", "presenter-secret-xyz"} {
		if strings.Contains(string(body), secret) {
			t.Fatalf("config leaked secret %q", secret)
		}
	}
	if !strings.Contains(string(body), `"packageReferenceConfigured": true`) {
		t.Fatalf("config should report package reference presence: %s", body)
	}
	if strings.Contains(string(body), `"packageReference":`) {
		t.Fatalf("config must not return the package reference value: %s", body)
	}
	_ = app
}

func TestSubmitValidationFailureIsAuditedAndNotTransmitted(t *testing.T) {
	stub := newGatewayStub(t, http.StatusOK, ackXML)
	app, srv := newTestApp(t, stub.server.URL, nil)
	filing := deepCopyFiling(app.cfg.Filing)
	filing.Confirmation.ReviewDate = "2026-12-04"
	resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/submit", filing)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	if len(stub.Requests()) != 0 {
		t.Fatal("invalid filing must not be transmitted")
	}
	events := readAuditEvents(t, app.audit.Path())
	if len(events) != 1 || events[0].Action != "submit" || events[0].Outcome != "blocked" || !strings.Contains(events[0].Reason, "reviewDate") {
		t.Fatalf("unexpected audit events: %+v", events)
	}
}

func TestAuditEndpointReturnsRecentEvents(t *testing.T) {
	app, srv := newTestApp(t, "http://127.0.0.1:1", nil)
	if resp, body := doJSON(t, http.MethodGet, srv.URL+"/api/preview", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("preview status = %d body=%s", resp.StatusCode, body)
	}
	resp, body := doJSON(t, http.MethodGet, srv.URL+"/api/audit?limit=10", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("audit status = %d body=%s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), `"action": "preview"`) {
		t.Fatalf("audit response missing preview event: %s", body)
	}
	_ = app
}

func TestHealthReportsUnwritableAudit(t *testing.T) {
	_, srv := newTestApp(t, "http://127.0.0.1:1", func(cfg *Config, creds *Credentials) {
		// A directory cannot be opened as the append-only audit file.
		cfg.Audit.Path = t.TempDir()
	})
	resp, body := doJSON(t, http.MethodGet, srv.URL+"/healthz", nil)
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), `"status": "unhealthy"`) || !strings.Contains(string(body), `"writable": false`) {
		t.Fatalf("unexpected health body: %s", body)
	}
}

func TestIndexServesEmbeddedUI(t *testing.T) {
	_, srv := newTestApp(t, "http://127.0.0.1:1", nil)
	resp, body := doJSON(t, http.MethodGet, srv.URL+"/", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "test portal") {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
}
