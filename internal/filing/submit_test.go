package filing

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

type capturedPost struct {
	mu          sync.Mutex
	count       int
	body        []byte
	contentType string
	userAgent   string
}

func (c *capturedPost) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	c.mu.Lock()
	c.count++
	c.body = body
	c.contentType = r.Header.Get("Content-Type")
	c.userAgent = r.Header.Get("User-Agent")
	c.mu.Unlock()

	w.Header().Set("Content-Type", "text/xml; charset=UTF-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, `<GovTalkMessage><Header><MessageDetails><Qualifier>acknowledgement</Qualifier></MessageDetails></Header></GovTalkMessage>`)
}

func TestSubmitterPostsExactDocument(t *testing.T) {
	capture := &capturedPost{}
	server := httptest.NewServer(capture)
	defer server.Close()

	doc := []byte(`<GovTalkMessage><EnvelopeVersion>2.0</EnvelopeVersion></GovTalkMessage>`)
	sub := NewSubmitter(server.URL)
	result, err := sub.Submit(context.Background(), doc)
	if err != nil {
		t.Fatalf("Submit() error: %v", err)
	}
	if !result.Accepted {
		t.Fatalf("Accepted = false, status = %d", result.HTTPStatus)
	}
	if result.HTTPStatus != http.StatusOK {
		t.Errorf("HTTPStatus = %d, want 200", result.HTTPStatus)
	}
	if !bytes.Equal(capture.body, doc) {
		t.Errorf("posted body = %q, want %q", capture.body, doc)
	}
	if capture.contentType != "text/xml; charset=UTF-8" {
		t.Errorf("Content-Type = %q", capture.contentType)
	}
	if capture.userAgent != "ch-filing-portal/1.0" {
		t.Errorf("User-Agent = %q", capture.userAgent)
	}
}

func TestSubmitterReportsHTTPRejection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, "rejected")
	}))
	defer server.Close()

	result, err := NewSubmitter(server.URL).Submit(context.Background(), []byte("<x/>"))
	if err != nil {
		t.Fatalf("Submit() error: %v", err)
	}
	if result.Accepted {
		t.Fatal("Accepted = true for HTTP 400")
	}
	if result.HTTPStatus != http.StatusBadRequest {
		t.Errorf("HTTPStatus = %d, want 400", result.HTTPStatus)
	}
	if string(result.ResponseBody) != "rejected" {
		t.Errorf("ResponseBody = %q", result.ResponseBody)
	}
}

func TestSubmitterDoesNotFollowRedirects(t *testing.T) {
	var finalCount int
	final := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		finalCount++
		w.WriteHeader(http.StatusOK)
	}))
	defer final.Close()

	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, final.URL, http.StatusFound)
	}))
	defer redirect.Close()

	result, err := NewSubmitter(redirect.URL).Submit(context.Background(), []byte("<x/>"))
	if err != nil {
		t.Fatalf("Submit() error: %v", err)
	}
	if result.Accepted {
		t.Fatal("Accepted = true for a redirect")
	}
	if result.HTTPStatus != http.StatusFound {
		t.Errorf("HTTPStatus = %d, want 302", result.HTTPStatus)
	}
	if finalCount != 0 {
		t.Errorf("redirect target was called %d times, want 0", finalCount)
	}
}

func TestSubmitterRequiresGatewayURL(t *testing.T) {
	_, err := (&Submitter{}).Submit(context.Background(), []byte("<x/>"))
	if err == nil {
		t.Fatal("Submit() succeeded without a gateway URL")
	}
}

func TestSubmitterRejectsGovTalkErrorWithHTTP200(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/xml; charset=UTF-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `<GovTalkMessage><Header><MessageDetails><Qualifier>error</Qualifier></MessageDetails></Header><GovTalkDetails><GovTalkErrors><Error><RaisedBy>CompanyHouse</RaisedBy><Type>business</Type><Text>rejected</Text></Error></GovTalkErrors></GovTalkDetails></GovTalkMessage>`)
	}))
	defer server.Close()

	result, err := NewSubmitter(server.URL).Submit(context.Background(), []byte("<x/>"))
	if err != nil {
		t.Fatalf("Submit() error: %v", err)
	}
	if result.Accepted {
		t.Fatal("Accepted = true for a GovTalk error envelope")
	}
	if result.Reason != "gateway returned a GovTalk error envelope" {
		t.Errorf("Reason = %q", result.Reason)
	}
}

func TestSubmitterRejectsUnparseableSuccessResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "OK")
	}))
	defer server.Close()

	result, err := NewSubmitter(server.URL).Submit(context.Background(), []byte("<x/>"))
	if err != nil {
		t.Fatalf("Submit() error: %v", err)
	}
	if result.Accepted {
		t.Fatal("Accepted = true for a non-XML response")
	}
}

func TestSubmitterRejectsDifferentQualifier(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `<GovTalkMessage><Header><MessageDetails><Qualifier>poll</Qualifier></MessageDetails></Header></GovTalkMessage>`)
	}))
	defer server.Close()

	result, err := NewSubmitter(server.URL).Submit(context.Background(), []byte("<x/>"))
	if err != nil {
		t.Fatalf("Submit() error: %v", err)
	}
	if result.Accepted {
		t.Fatal("Accepted = true for an unexpected qualifier")
	}
}
