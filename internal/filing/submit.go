package filing

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"time"
)

const maxGatewayResponse = 1 << 20 // 1 MiB

// SubmitResult is the outcome of an HTTP exchange with the XML Gateway.
type SubmitResult struct {
	HTTPStatus   int
	Accepted     bool
	ResponseBody []byte
}

// Submitter posts a rendered GovTalk envelope to the XML Gateway.
type Submitter struct {
	Client     *http.Client
	GatewayURL string
}

// NewSubmitter returns a Submitter with a bounded timeout and no redirect
// following.
func NewSubmitter(gatewayURL string) *Submitter {
	return &Submitter{
		GatewayURL: gatewayURL,
		Client: &http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// Submit transmits the document. Transport errors are returned; HTTP-level
// rejections are reported in SubmitResult so the caller can audit them. The
// document itself is never included in an error or log message.
func (s *Submitter) Submit(ctx context.Context, document []byte) (SubmitResult, error) {
	if s == nil {
		return SubmitResult{}, fmt.Errorf("submitter is not configured")
	}
	if s.GatewayURL == "" {
		return SubmitResult{}, fmt.Errorf("gateway URL is not configured")
	}
	client := s.Client
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.GatewayURL, bytes.NewReader(document))
	if err != nil {
		return SubmitResult{}, fmt.Errorf("create gateway request: %w", err)
	}
	req.Header.Set("Content-Type", "text/xml; charset=UTF-8")
	req.Header.Set("Accept", "text/xml, application/xml")
	req.Header.Set("User-Agent", "ch-filing-portal/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return SubmitResult{}, fmt.Errorf("post to gateway: %w", err)
	}
	defer resp.Body.Close()

	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxGatewayResponse+1))
	if readErr != nil {
		return SubmitResult{HTTPStatus: resp.StatusCode}, fmt.Errorf("read gateway response: %w", readErr)
	}
	truncated := len(body) > maxGatewayResponse
	if truncated {
		body = body[:maxGatewayResponse]
	}
	result := SubmitResult{
		HTTPStatus:   resp.StatusCode,
		ResponseBody: body,
		Accepted:     resp.StatusCode >= 200 && resp.StatusCode < 300,
	}
	if truncated {
		result.Accepted = false
	}
	return result, nil
}
