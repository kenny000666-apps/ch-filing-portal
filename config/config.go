// Package config loads the single embedded configuration file used by the
// portal. Company and filing values live in company.json so they can be edited
// without touching Go code.
package config

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

//go:embed company.json
var embeddedJSON []byte

// presenterEmailRE matches the Executable_ch.xsd EmailAddress pattern used in
// SenderDetails, so an invalid presenter email fails at startup rather than at
// the gateway.
var presenterEmailRE = regexp.MustCompile(`^[A-Za-z0-9._\-]{1,64}@[A-Za-z0-9._\-]{1,64}$`)

// Address is a postal address. The CS01 submission does not carry a registered
// office address, but it is retained for review in the portal.
type Address struct {
	Premise      string `json:"premise"`
	Street       string `json:"street"`
	Thoroughfare string `json:"thoroughfare,omitempty"`
	PostTown     string `json:"postTown"`
	County       string `json:"county,omitempty"`
	Country      string `json:"country"`
	Postcode     string `json:"postcode"`
}

// Company holds the company details shown in the review UI and, where the CS01
// schema supports them, sent to Companies House.
type Company struct {
	Name             string   `json:"name"`
	Number           string   `json:"number"`
	ConfirmationDate string   `json:"confirmationDate"` // YYYY-MM-DD, becomes CS01 ReviewDate
	RegisteredOffice Address  `json:"registeredOffice"`
	SICCodes         []string `json:"sicCodes"`
	RegisteredEmail  string   `json:"registeredEmail"`
}

// ShareClass describes one class of issued share capital.
type ShareClass struct {
	ShareClass            string `json:"shareClass"`
	PrescribedParticulars string `json:"prescribedParticulars"`
	NumShares             string `json:"numShares"`
	AggregateNominalValue string `json:"aggregateNominalValue"`
	// The following values are kept for review only. StatementOfCapitalType in
	// the published CS01 schema has no per-share paid/unpaid or nominal fields.
	NominalValuePerShare string `json:"nominalValuePerShare,omitempty"`
	AmountPaidPerShare   string `json:"amountPaidPerShare,omitempty"`
	AmountUnpaidPerShare string `json:"amountUnpaidPerShare,omitempty"`
}

// StatementOfCapital is the CS01 statement of capital.
type StatementOfCapital struct {
	Currency                   string       `json:"currency"`
	TotalAmountUnpaid          string       `json:"totalAmountUnpaid"`
	TotalNumberOfIssuedShares  string       `json:"totalNumberOfIssuedShares"`
	TotalAggregateNominalValue string       `json:"totalAggregateNominalValue"`
	Shares                     []ShareClass `json:"shares"`
}

// PersonName is split because the CS01 Shareholders/Name element uses Surname
// and optional Forename.
type PersonName struct {
	Surname  string `json:"surname"`
	Forename string `json:"forename,omitempty"`
}

// Shareholder is one CS01 Shareholdings entry.
type Shareholder struct {
	ShareClass string     `json:"shareClass"`
	NumberHeld string     `json:"numberHeld"`
	Name       PersonName `json:"name"`
}

// PSC is review-only. CS01 schema v1-3 does not carry PSC data; PSC changes are
// filed using the separate PSC forms.
type PSC struct {
	Name             string   `json:"name"`
	NotifiedOn       string   `json:"notifiedOn"`
	NaturesOfControl []string `json:"naturesOfControl"`
}

// Director is review-only. Appointments and changes are filed using the
// separate officer forms.
type Director struct {
	Name        string `json:"name"`
	AppointedOn string `json:"appointedOn"`
}

// Declarations are the CS01 confirmations.
type Declarations struct {
	TradingOnMarket              bool `json:"tradingOnMarket"`
	DTR5Applies                  bool `json:"dtr5Applies"`
	AcceptLawfulPurposeStatement bool `json:"acceptLawfulPurposeStatement"`
	StateConfirmation            bool `json:"stateConfirmation"`
}

// Filing is the editable payload returned by GET /api/cs01 and accepted by the
// preview and submit endpoints.
type Filing struct {
	Company            Company            `json:"company"`
	StatementOfCapital StatementOfCapital `json:"statementOfCapital"`
	Shareholders       []Shareholder      `json:"shareholders"`
	PSC                []PSC              `json:"psc"`
	Directors          []Director         `json:"directors"`
	Declarations       Declarations       `json:"declarations"`
}

// Runtime holds non-secret submission settings from the embedded config. Some
// values may be overridden by environment variables.
type Runtime struct {
	GatewayURL       string `json:"gatewayURL"`
	PackageReference string `json:"packageReference"`
	PresenterEmail   string `json:"presenterEmail"`
	GatewayTest      bool   `json:"gatewayTest"`
}

// File is the shape of the single embedded config file.
type File struct {
	Filing  Filing  `json:"filing"`
	Runtime Runtime `json:"runtime"`
}

// Default parses the embedded config file.
func Default() (File, error) {
	return Parse(embeddedJSON)
}

// Parse decodes a config file strictly, so misspelled keys fail at startup
// rather than being silently ignored.
func Parse(data []byte) (File, error) {
	var f File
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return File{}, fmt.Errorf("parse embedded config: %w", err)
	}
	if err := f.Runtime.validate(); err != nil {
		return File{}, err
	}
	return f, nil
}

func (r Runtime) validate() error {
	if strings.TrimSpace(r.GatewayURL) == "" {
		return fmt.Errorf("runtime.gatewayURL must not be empty")
	}
	u, err := url.Parse(r.GatewayURL)
	if err != nil {
		return fmt.Errorf("runtime.gatewayURL: %w", err)
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return fmt.Errorf("runtime.gatewayURL must be an http(s) URL")
	}
	if u.Host == "" {
		return fmt.Errorf("runtime.gatewayURL must include a host")
	}
	if email := strings.TrimSpace(r.PresenterEmail); email != "" && !presenterEmailRE.MatchString(email) {
		return fmt.Errorf("runtime.presenterEmail must match the published SenderDetails EmailAddress pattern")
	}
	return nil
}

// WithEnv applies the optional non-secret environment overrides. Credentials
// are deliberately not part of Runtime; they are loaded separately.
//
//	CH_PACKAGE_REFERENCE  software package reference issued by Companies House
//	CH_GATEWAY_URL        override the submission gateway (e.g. a local fake)
//	CH_GATEWAY_TEST       1/true to set <GatewayTest>1</GatewayTest>
func (r Runtime) WithEnv(getenv func(string) string) Runtime {
	if v := strings.TrimSpace(getenv("CH_PACKAGE_REFERENCE")); v != "" {
		r.PackageReference = v
	}
	if v := strings.TrimSpace(getenv("CH_GATEWAY_URL")); v != "" {
		r.GatewayURL = v
	}
	if v := strings.TrimSpace(getenv("CH_GATEWAY_TEST")); v != "" {
		r.GatewayTest = truthy(v)
	}
	return r
}

func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "y", "on":
		return true
	default:
		return false
	}
}

// IsPlaceholder reports whether a value is a clearly-marked template
// placeholder of the form __NAME__.
func IsPlaceholder(v string) bool {
	v = strings.TrimSpace(v)
	return len(v) > 4 && strings.HasPrefix(v, "__") && strings.HasSuffix(v, "__")
}
