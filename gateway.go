package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const maxGatewayResponse = 10 << 20 // 10 MiB

type GatewayClient struct {
	URL       string
	HTTP      *http.Client
	UserAgent string
}

func NewGatewayClient(cfg GatewayConfig, version string) *GatewayClient {
	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &GatewayClient{
		URL: cfg.URL,
		HTTP: &http.Client{
			Timeout: timeout,
		},
		UserAgent: "ch-filing-portal/" + version,
	}
}

type GatewayResult struct {
	HTTPStatus         int                `json:"httpStatus"`
	Class              string             `json:"class,omitempty"`
	Qualifier          string             `json:"qualifier,omitempty"`
	TransactionID      string             `json:"transactionId,omitempty"`
	GatewayTimestamp   string             `json:"gatewayTimestamp,omitempty"`
	Errors             []GovTalkError     `json:"errors,omitempty"`
	SubmissionStatuses []SubmissionStatus `json:"submissionStatuses,omitempty"`
	RawXML             string             `json:"rawXml,omitempty"`
}

type GovTalkError struct {
	RaisedBy string   `json:"raisedBy,omitempty"`
	Number   int      `json:"number,omitempty"`
	Type     string   `json:"type,omitempty"`
	Text     []string `json:"text,omitempty"`
	Location []string `json:"location,omitempty"`
}

func (e GovTalkError) String() string {
	var parts []string
	if e.RaisedBy != "" {
		parts = append(parts, "raisedBy="+e.RaisedBy)
	}
	if e.Number != 0 {
		parts = append(parts, fmt.Sprintf("number=%d", e.Number))
	}
	if e.Type != "" {
		parts = append(parts, "type="+e.Type)
	}
	if len(e.Text) > 0 {
		parts = append(parts, strings.Join(e.Text, " "))
	}
	return strings.Join(parts, " ")
}

type SubmissionStatus struct {
	SubmissionNumber  string      `json:"submissionNumber"`
	StatusCode        string      `json:"statusCode"`
	CompanyNumber     string      `json:"companyNumber,omitempty"`
	CustomerReference string      `json:"customerReference,omitempty"`
	Rejections        []Rejection `json:"rejections,omitempty"`
	Examiner          *Examiner   `json:"examiner,omitempty"`
}

type Rejection struct {
	Code           string `json:"code"`
	Description    string `json:"description"`
	InstanceNumber string `json:"instanceNumber,omitempty"`
}

type Examiner struct {
	Telephone string `json:"telephone,omitempty"`
	Comment   string `json:"comment,omitempty"`
}

func (r *GatewayResult) HasGovTalkErrors() bool {
	return len(r.Errors) > 0
}

func (r *GatewayResult) ErrorSummary() string {
	if len(r.Errors) == 0 {
		if r.HTTPStatus < 200 || r.HTTPStatus >= 300 {
			return fmt.Sprintf("gateway returned HTTP %d", r.HTTPStatus)
		}
		return ""
	}
	parts := make([]string, 0, len(r.Errors))
	for _, e := range r.Errors {
		parts = append(parts, e.String())
	}
	return strings.Join(parts, "; ")
}

func (g *GatewayClient) Post(ctx context.Context, envelope []byte) (*GatewayResult, error) {
	if g == nil || g.HTTP == nil {
		return nil, fmt.Errorf("gateway client is not configured")
	}
	if strings.TrimSpace(g.URL) == "" {
		return nil, fmt.Errorf("gateway URL is not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.URL, bytes.NewReader(envelope))
	if err != nil {
		return nil, fmt.Errorf("build gateway request: %w", err)
	}
	req.Header.Set("Content-Type", "text/xml; charset=UTF-8")
	req.Header.Set("Accept", "text/xml")
	if g.UserAgent != "" {
		req.Header.Set("User-Agent", g.UserAgent)
	}

	resp, err := g.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("post to gateway: %w", err)
	}
	defer resp.Body.Close()

	limited := io.LimitReader(resp.Body, maxGatewayResponse+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("read gateway response: %w", err)
	}
	if len(body) > maxGatewayResponse {
		return nil, fmt.Errorf("gateway response exceeded %d bytes", maxGatewayResponse)
	}

	result, parseErr := ParseGatewayResponse(body)
	if result == nil {
		result = &GatewayResult{HTTPStatus: resp.StatusCode}
	}
	result.HTTPStatus = resp.StatusCode
	return result, parseErr
}

type govTalkEnvelopeXML struct {
	XMLName xml.Name `xml:"GovTalkMessage"`
	Header  struct {
		MessageDetails struct {
			Class            string `xml:"Class"`
			Qualifier        string `xml:"Qualifier"`
			TransactionID    string `xml:"TransactionID"`
			GatewayTimestamp string `xml:"GatewayTimestamp"`
		} `xml:"MessageDetails"`
	} `xml:"Header"`
	GovTalkDetails struct {
		GovTalkErrors struct {
			Errors []struct {
				RaisedBy string   `xml:"RaisedBy"`
				Number   int      `xml:"Number"`
				Type     string   `xml:"Type"`
				Text     []string `xml:"Text"`
				Location []string `xml:"Location"`
			} `xml:"Error"`
		} `xml:"GovTalkErrors"`
	} `xml:"GovTalkDetails"`
	Body struct {
		SubmissionStatus *struct {
			Status []struct {
				SubmissionNumber  string `xml:"SubmissionNumber"`
				StatusCode        string `xml:"StatusCode"`
				CompanyNumber     string `xml:"CompanyNumber"`
				CustomerReference string `xml:"CustomerReference"`
				Rejections        struct {
					Reject []struct {
						RejectCode     string `xml:"RejectCode"`
						Description    string `xml:"Description"`
						InstanceNumber string `xml:"InstanceNumber"`
					} `xml:"Reject"`
				} `xml:"Rejections"`
				Examiner *struct {
					Telephone string `xml:"Telephone"`
					Comment   string `xml:"Comment"`
				} `xml:"Examiner"`
			} `xml:"Status"`
		} `xml:"SubmissionStatus"`
	} `xml:"Body"`
}

func ParseGatewayResponse(body []byte) (*GatewayResult, error) {
	var env govTalkEnvelopeXML
	if err := xml.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("gateway response is not a valid GovTalk XML document: %w", err)
	}

	result := &GatewayResult{
		Class:            strings.TrimSpace(env.Header.MessageDetails.Class),
		Qualifier:        strings.TrimSpace(env.Header.MessageDetails.Qualifier),
		TransactionID:    strings.TrimSpace(env.Header.MessageDetails.TransactionID),
		GatewayTimestamp: strings.TrimSpace(env.Header.MessageDetails.GatewayTimestamp),
		RawXML:           string(body),
	}
	for _, e := range env.GovTalkDetails.GovTalkErrors.Errors {
		result.Errors = append(result.Errors, GovTalkError{
			RaisedBy: strings.TrimSpace(e.RaisedBy),
			Number:   e.Number,
			Type:     strings.TrimSpace(e.Type),
			Text:     cleanStrings(e.Text),
			Location: cleanStrings(e.Location),
		})
	}
	if env.Body.SubmissionStatus != nil {
		for _, s := range env.Body.SubmissionStatus.Status {
			status := SubmissionStatus{
				SubmissionNumber:  strings.TrimSpace(s.SubmissionNumber),
				StatusCode:        strings.TrimSpace(s.StatusCode),
				CompanyNumber:     strings.TrimSpace(s.CompanyNumber),
				CustomerReference: strings.TrimSpace(s.CustomerReference),
			}
			for _, r := range s.Rejections.Reject {
				status.Rejections = append(status.Rejections, Rejection{
					Code:           strings.TrimSpace(r.RejectCode),
					Description:    strings.TrimSpace(r.Description),
					InstanceNumber: strings.TrimSpace(r.InstanceNumber),
				})
			}
			if s.Examiner != nil {
				status.Examiner = &Examiner{
					Telephone: strings.TrimSpace(s.Examiner.Telephone),
					Comment:   strings.TrimSpace(s.Examiner.Comment),
				}
			}
			result.SubmissionStatuses = append(result.SubmissionStatuses, status)
		}
	}
	return result, nil
}

func cleanStrings(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}
