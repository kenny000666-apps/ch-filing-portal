package filing

import (
	"bytes"
	"context"
	"encoding/xml"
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
	// Reason explains a non-accepted result in safe, non-secret terms.
	Reason string
}

// gatewayReply is the small part of a GovTalk reply needed to tell an
// acknowledgement or response from an error.
type gatewayReply struct {
	Header struct {
		MessageDetails struct {
			Qualifier string `xml:"Qualifier"`
		} `xml:"MessageDetails"`
	} `xml:"Header"`
	GovTalkDetails struct {
		GovTalkErrors *struct{} `xml:"GovTalkErrors"`
	} `xml:"GovTalkDetails"`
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
//
// A 2xx status is not sufficient for acceptance: the gateway can return a
// GovTalk error envelope with HTTP 200. The reply is parsed and only an
// acknowledgement or response qualifier, without GovTalkErrors, is accepted.
// Anything that cannot be confirmed fails closed.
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
	}
	switch {
	case truncated:
		result.Reason = "gateway response exceeded the 1 MiB limit"
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		result.Reason = fmt.Sprintf("gateway returned HTTP %d", resp.StatusCode)
	default:
		var reply gatewayReply
		if err := xml.Unmarshal(body, &reply); err != nil {
			result.Reason = "gateway response was not a GovTalk XML envelope"
			break
		}
		switch qualifier := reply.Header.MessageDetails.Qualifier; {
		case qualifier == "error" || reply.GovTalkDetails.GovTalkErrors != nil:
			result.Reason = "gateway returned a GovTalk error envelope"
		case qualifier == "acknowledgement" || qualifier == "response":
			result.Accepted = true
		default:
			result.Reason = fmt.Sprintf("gateway returned unexpected qualifier %q", qualifier)
		}
	}
	return result, nil
}
