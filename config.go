package main

import (
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"regexp"
	"strings"
	"time"
)

// embeddedConfig is the default, non-secret filing configuration. Deployments
// can point CONFIG_PATH at a mounted JSON file to change these values without
// rebuilding the binary.
//
//go:embed config/config.json
var embeddedConfig []byte

const (
	defaultBind = ":8080"
)

type Config struct {
	Server  ServerConfig  `json:"server"`
	Filing  Filing        `json:"filing"`
	Gateway GatewayConfig `json:"gateway"`
	Audit   AuditConfig   `json:"audit"`
}

type ServerConfig struct {
	Bind string `json:"bind"`
}

type GatewayConfig struct {
	URL              string `json:"url"`
	Class            string `json:"class"`
	FormIdentifier   string `json:"formIdentifier"`
	PackageReference string `json:"packageReference"`
	GatewayTest      bool   `json:"gatewayTest"`
	SenderEmail      string `json:"senderEmail"`
	TimeoutSeconds   int    `json:"timeoutSeconds"`
}

type AuditConfig struct {
	Path string `json:"path"`
}

type Filing struct {
	Company            Company            `json:"company"`
	Confirmation       Confirmation       `json:"confirmation"`
	StatementOfCapital StatementOfCapital `json:"statementOfCapital"`
	Shareholdings      []Shareholding     `json:"shareholdings"`
	RegisterContext    RegisterContext    `json:"registerContext"`

	// DateSigned, SubmissionNumber and TransactionID are optional. They are
	// filled in by the server when blank. The UI sends them back from the
	// preview so that the previewed submission number is the one that is
	// actually transmitted.
	DateSigned       string `json:"dateSigned,omitempty"`
	SubmissionNumber string `json:"submissionNumber,omitempty"`
	TransactionID    string `json:"transactionId,omitempty"`
}

type Company struct {
	Name             string   `json:"name"`
	Number           string   `json:"number"`
	RegisteredOffice Address  `json:"registeredOffice"`
	SICCodes         []string `json:"sicCodes"`
	RegisteredEmail  string   `json:"registeredEmail"`
}

type Address struct {
	Premise  string `json:"premise"`
	Street   string `json:"street"`
	PostTown string `json:"postTown"`
	County   string `json:"county,omitempty"`
	Country  string `json:"country"`
	Postcode string `json:"postcode"`
}

type Confirmation struct {
	ReviewDate                            string `json:"reviewDate"`
	TradingOnMarket                       bool   `json:"tradingOnMarket"`
	DTR5Applies                           bool   `json:"dtr5Applies"`
	PSCExemptAsTradingOnRegulatedMarket   bool   `json:"pscExemptAsTradingOnRegulatedMarket"`
	PSCExemptAsSharesAdmittedOnMarket     bool   `json:"pscExemptAsSharesAdmittedOnMarket"`
	PSCExemptAsTradingOnUKRegulatedMarket bool   `json:"pscExemptAsTradingOnUKRegulatedMarket"`
	AcceptLawfulPurposeStatement          bool   `json:"acceptLawfulPurposeStatement"`
	StateConfirmation                     bool   `json:"stateConfirmation"`
}

type StatementOfCapital struct {
	Currency                   string  `json:"currency"`
	TotalAmountUnpaid          string  `json:"totalAmountUnpaid"`
	TotalNumberOfIssuedShares  string  `json:"totalNumberOfIssuedShares"`
	TotalAggregateNominalValue string  `json:"totalAggregateNominalValue"`
	Shares                     []Share `json:"shares"`
}

type Share struct {
	Class                 string `json:"class"`
	PrescribedParticulars string `json:"prescribedParticulars"`
	Number                string `json:"number"`
	AggregateNominalValue string `json:"aggregateNominalValue"`
	NominalValuePerShare  string `json:"nominalValuePerShare,omitempty"`
	AmountPaidPerShare    string `json:"amountPaidPerShare,omitempty"`
	AmountUnpaidPerShare  string `json:"amountUnpaidPerShare,omitempty"`
}

type Shareholding struct {
	ShareClass   string        `json:"shareClass"`
	NumberHeld   string        `json:"numberHeld"`
	Shareholders []Shareholder `json:"shareholders"`
}

type Shareholder struct {
	Surname  string `json:"surname"`
	Forename string `json:"forename"`
}

type RegisterContext struct {
	Disclaimer string     `json:"disclaimer"`
	Directors  []Director `json:"directors"`
	PSCs       []PSC      `json:"pscs"`
}

type Director struct {
	FullName    string `json:"fullName"`
	Role        string `json:"role"`
	AppointedOn string `json:"appointedOn"`
}

type PSC struct {
	Name             string   `json:"name"`
	NaturesOfControl []string `json:"naturesOfControl"`
}

// Credentials are supplied only through the process environment. They are
// never read from the JSON config and are never returned to the browser.
type Credentials struct {
	CompanyNumber     string
	CompanyAuthCode   string
	PresenterID       string
	PresenterAuthCode string
	PackageReference  string
}

type CredentialStatus struct {
	CHCompanyNumber     bool `json:"CH_COMPANY_NUMBER"`
	CHAuthCode          bool `json:"CH_AUTH_CODE"`
	CHPresenterID       bool `json:"CH_PRESENTER_ID"`
	CHPresenterAuthCode bool `json:"CH_PRESENTER_AUTH_CODE"`
	CHPackageReference  bool `json:"CH_PACKAGE_REFERENCE"`
}

type MissingCredential struct {
	Name        string `json:"name"`
	Env         string `json:"env"`
	Description string `json:"description"`
}

var (
	companyNumberRE = regexp.MustCompile(`^[0-9]{8}$`)
	sicCodeRE       = regexp.MustCompile(`^[0-9]{4,5}$`)
	decimalRE       = regexp.MustCompile(`^[+-]?[0-9]+(\.[0-9]{1,6})?$`)
	currencyRE      = regexp.MustCompile(`^[A-Z]{3}$`)
	submissionNoRE  = regexp.MustCompile(`^[A-Za-z0-9]{6}$`)
	transactionIDRE = regexp.MustCompile(`^[0-9A-F]{1,32}$`)
)

func loadConfig() (Config, error) {
	var raw []byte
	path := strings.TrimSpace(os.Getenv("CONFIG_PATH"))
	if path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			return Config{}, fmt.Errorf("read CONFIG_PATH %q: %w", path, err)
		}
		raw = b
	} else {
		raw = embeddedConfig
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var cfg Config
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("decode config: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return Config{}, errors.New("decode config: trailing JSON content")
		}
		return Config{}, fmt.Errorf("decode config: %w", err)
	}

	cfg.normalize()
	if errs := cfg.validateStatic(); len(errs) > 0 {
		return Config{}, fmt.Errorf("invalid config: %s", strings.Join(errs, "; "))
	}
	return cfg, nil
}

// applyEnvOverrides applies the small number of environment overrides that are
// useful for containers and local testing. Credentials are handled separately
// by loadCredentials; these values are not secrets.
func (c *Config) applyEnvOverrides() {
	if v := strings.TrimSpace(os.Getenv("BIND")); v != "" {
		c.Server.Bind = v
	}
	if v := strings.TrimSpace(os.Getenv("CH_AUDIT_LOG")); v != "" {
		c.Audit.Path = v
	}
	if v := strings.TrimSpace(os.Getenv("CH_GATEWAY_URL")); v != "" {
		c.Gateway.URL = v
	}
}

func (c *Config) normalize() {
	if strings.TrimSpace(c.Server.Bind) == "" {
		c.Server.Bind = defaultBind
	}
	c.Server.Bind = strings.TrimSpace(c.Server.Bind)

	c.Gateway.URL = strings.TrimSpace(c.Gateway.URL)
	c.Gateway.Class = strings.TrimSpace(c.Gateway.Class)
	c.Gateway.FormIdentifier = strings.TrimSpace(c.Gateway.FormIdentifier)
	c.Gateway.PackageReference = strings.TrimSpace(c.Gateway.PackageReference)
	c.Gateway.SenderEmail = strings.TrimSpace(c.Gateway.SenderEmail)
	if c.Gateway.Class == "" {
		c.Gateway.Class = "ConfirmationStatement"
	}
	if c.Gateway.FormIdentifier == "" {
		c.Gateway.FormIdentifier = "ConfirmationStatement"
	}
	if c.Gateway.URL == "" {
		c.Gateway.URL = "https://xmlgw.companieshouse.gov.uk/v1-0/xmlgw/Gateway"
	}
	if c.Gateway.TimeoutSeconds <= 0 {
		c.Gateway.TimeoutSeconds = 30
	}
	c.Audit.Path = strings.TrimSpace(c.Audit.Path)
	if c.Audit.Path == "" {
		c.Audit.Path = "audit.log"
	}

	c.Filing.normalize()
}

func (f *Filing) normalize() {
	f.Company.Name = collapseSpace(f.Company.Name)
	f.Company.Number = strings.TrimSpace(f.Company.Number)
	f.Company.RegisteredEmail = strings.TrimSpace(f.Company.RegisteredEmail)
	f.Company.RegisteredOffice.Premise = collapseSpace(f.Company.RegisteredOffice.Premise)
	f.Company.RegisteredOffice.Street = collapseSpace(f.Company.RegisteredOffice.Street)
	f.Company.RegisteredOffice.PostTown = collapseSpace(f.Company.RegisteredOffice.PostTown)
	f.Company.RegisteredOffice.County = collapseSpace(f.Company.RegisteredOffice.County)
	f.Company.RegisteredOffice.Country = collapseSpace(f.Company.RegisteredOffice.Country)
	f.Company.RegisteredOffice.Postcode = strings.ToUpper(strings.TrimSpace(f.Company.RegisteredOffice.Postcode))
	for i := range f.Company.SICCodes {
		f.Company.SICCodes[i] = strings.TrimSpace(f.Company.SICCodes[i])
	}

	f.Confirmation.ReviewDate = strings.TrimSpace(f.Confirmation.ReviewDate)
	f.DateSigned = strings.TrimSpace(f.DateSigned)
	f.SubmissionNumber = strings.TrimSpace(f.SubmissionNumber)
	f.TransactionID = strings.TrimSpace(f.TransactionID)

	f.StatementOfCapital.Currency = strings.ToUpper(strings.TrimSpace(f.StatementOfCapital.Currency))
	f.StatementOfCapital.TotalAmountUnpaid = strings.TrimSpace(f.StatementOfCapital.TotalAmountUnpaid)
	f.StatementOfCapital.TotalNumberOfIssuedShares = strings.TrimSpace(f.StatementOfCapital.TotalNumberOfIssuedShares)
	f.StatementOfCapital.TotalAggregateNominalValue = strings.TrimSpace(f.StatementOfCapital.TotalAggregateNominalValue)
	for i := range f.StatementOfCapital.Shares {
		s := &f.StatementOfCapital.Shares[i]
		s.Class = collapseSpace(s.Class)
		s.PrescribedParticulars = strings.TrimSpace(s.PrescribedParticulars)
		s.Number = strings.TrimSpace(s.Number)
		s.AggregateNominalValue = strings.TrimSpace(s.AggregateNominalValue)
		s.NominalValuePerShare = strings.TrimSpace(s.NominalValuePerShare)
		s.AmountPaidPerShare = strings.TrimSpace(s.AmountPaidPerShare)
		s.AmountUnpaidPerShare = strings.TrimSpace(s.AmountUnpaidPerShare)
	}
	for i := range f.Shareholdings {
		h := &f.Shareholdings[i]
		h.ShareClass = collapseSpace(h.ShareClass)
		h.NumberHeld = strings.TrimSpace(h.NumberHeld)
		for j := range h.Shareholders {
			h.Shareholders[j].Surname = collapseSpace(h.Shareholders[j].Surname)
			h.Shareholders[j].Forename = collapseSpace(h.Shareholders[j].Forename)
		}
	}
	for i := range f.RegisterContext.Directors {
		f.RegisterContext.Directors[i].FullName = collapseSpace(f.RegisterContext.Directors[i].FullName)
		f.RegisterContext.Directors[i].Role = collapseSpace(f.RegisterContext.Directors[i].Role)
		f.RegisterContext.Directors[i].AppointedOn = strings.TrimSpace(f.RegisterContext.Directors[i].AppointedOn)
	}
	for i := range f.RegisterContext.PSCs {
		f.RegisterContext.PSCs[i].Name = collapseSpace(f.RegisterContext.PSCs[i].Name)
		for j := range f.RegisterContext.PSCs[i].NaturesOfControl {
			f.RegisterContext.PSCs[i].NaturesOfControl[j] = collapseSpace(f.RegisterContext.PSCs[i].NaturesOfControl[j])
		}
	}
}

func collapseSpace(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}

func (c *Config) validateStatic() []string {
	var errs []string
	if c.Gateway.URL == "" {
		errs = append(errs, "gateway.url is required")
	}
	if c.Gateway.Class == "" {
		errs = append(errs, "gateway.class is required")
	}
	if c.Gateway.FormIdentifier == "" {
		errs = append(errs, "gateway.formIdentifier is required")
	}
	if c.Audit.Path == "" {
		errs = append(errs, "audit.path is required")
	}
	errs = append(errs, c.Filing.Validate(time.Now().UTC())...)
	return errs
}

func (c Credentials) status() CredentialStatus {
	return CredentialStatus{
		CHCompanyNumber:     c.CompanyNumber != "",
		CHAuthCode:          c.CompanyAuthCode != "",
		CHPresenterID:       c.PresenterID != "",
		CHPresenterAuthCode: c.PresenterAuthCode != "",
		CHPackageReference:  c.PackageReference != "",
	}
}

// loadCredentials reads credentials from the environment and cross-checks the
// company number against the reviewed config. Values are only kept in memory.
func (c *Config) loadCredentials() (Credentials, error) {
	creds := Credentials{
		CompanyNumber:     strings.TrimSpace(os.Getenv("CH_COMPANY_NUMBER")),
		CompanyAuthCode:   strings.TrimSpace(os.Getenv("CH_AUTH_CODE")),
		PresenterID:       strings.TrimSpace(os.Getenv("CH_PRESENTER_ID")),
		PresenterAuthCode: strings.TrimSpace(os.Getenv("CH_PRESENTER_AUTH_CODE")),
		PackageReference:  firstNonEmpty(strings.TrimSpace(os.Getenv("CH_PACKAGE_REFERENCE")), c.Gateway.PackageReference),
	}

	var missing []string
	if creds.CompanyNumber == "" {
		missing = append(missing, "CH_COMPANY_NUMBER (company number for the filing)")
	}
	if creds.CompanyAuthCode == "" {
		missing = append(missing, "CH_AUTH_CODE (company authentication code)")
	}
	if len(missing) > 0 {
		return creds, fmt.Errorf("missing required credential(s): %s", strings.Join(missing, ", "))
	}
	if !companyNumberRE.MatchString(creds.CompanyNumber) {
		return creds, fmt.Errorf("CH_COMPANY_NUMBER must be exactly 8 digits")
	}
	if creds.CompanyNumber != c.Filing.Company.Number {
		return creds, fmt.Errorf("CH_COMPANY_NUMBER (%s) does not match config company number (%s); refusing to file a different company than the one reviewed", creds.CompanyNumber, c.Filing.Company.Number)
	}
	if n := len(creds.CompanyAuthCode); n < 6 || n > 8 {
		return creds, fmt.Errorf("CH_AUTH_CODE must be 6-8 characters (got %d)", n)
	}
	return creds, nil
}

func (c Credentials) missingForSubmit(cfg Config) []MissingCredential {
	var missing []MissingCredential
	if c.CompanyNumber == "" {
		missing = append(missing, MissingCredential{Name: "CH_COMPANY_NUMBER", Env: "CH_COMPANY_NUMBER", Description: "company number for the filing"})
	}
	if c.CompanyAuthCode == "" {
		missing = append(missing, MissingCredential{Name: "CH_AUTH_CODE", Env: "CH_AUTH_CODE", Description: "company authentication code"})
	}
	if c.PresenterID == "" {
		missing = append(missing, MissingCredential{Name: "CH_PRESENTER_ID", Env: "CH_PRESENTER_ID", Description: "software filing presenter ID issued by Companies House"})
	}
	if c.PresenterAuthCode == "" {
		missing = append(missing, MissingCredential{Name: "CH_PRESENTER_AUTH_CODE", Env: "CH_PRESENTER_AUTH_CODE", Description: "software filing presenter authentication code issued by Companies House"})
	}
	if c.PackageReference == "" {
		missing = append(missing, MissingCredential{Name: "CH_PACKAGE_REFERENCE", Env: "CH_PACKAGE_REFERENCE", Description: "Companies House software package reference; may alternatively be set as gateway.packageReference in the config file"})
	}
	return missing
}

func (c Credentials) missingForStatus() []MissingCredential {
	var missing []MissingCredential
	if c.PresenterID == "" {
		missing = append(missing, MissingCredential{Name: "CH_PRESENTER_ID", Env: "CH_PRESENTER_ID", Description: "software filing presenter ID issued by Companies House"})
	}
	if c.PresenterAuthCode == "" {
		missing = append(missing, MissingCredential{Name: "CH_PRESENTER_AUTH_CODE", Env: "CH_PRESENTER_AUTH_CODE", Description: "software filing presenter authentication code issued by Companies House"})
	}
	return missing
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// Validate checks the fields that are actually emitted in the CS01 payload.
// Register context (directors/PSCs/registered office) is deliberately not
// validated or required here, because it is not transmitted by this schema and
// must never block a valid CS01.
func (f Filing) Validate(now time.Time) []string {
	var errs []string
	add := func(field, msg string) { errs = append(errs, field+": "+msg) }

	if f.Company.Name == "" {
		add("company.name", "required")
	} else if len(f.Company.Name) < 3 || len(f.Company.Name) > 160 {
		add("company.name", "must be 3-160 characters")
	}
	if f.Company.Number == "" {
		add("company.number", "required")
	} else if !companyNumberRE.MatchString(f.Company.Number) {
		add("company.number", "must be exactly 8 digits")
	}
	if len(f.Company.SICCodes) == 0 {
		add("company.sicCodes", "at least one SIC code is required")
	} else if len(f.Company.SICCodes) > 4 {
		add("company.sicCodes", "CS01 allows at most 4 SIC codes")
	}
	seenSIC := map[string]bool{}
	for i, sic := range f.Company.SICCodes {
		if !sicCodeRE.MatchString(sic) {
			add(fmt.Sprintf("company.sicCodes[%d]", i), "must be 4-5 digits")
		}
		if seenSIC[sic] {
			add(fmt.Sprintf("company.sicCodes[%d]", i), "duplicate SIC code")
		}
		seenSIC[sic] = true
	}
	if f.Company.RegisteredEmail == "" {
		add("company.registeredEmail", "required")
	} else if len(f.Company.RegisteredEmail) > 256 {
		add("company.registeredEmail", "must be at most 256 characters")
	} else if !strings.Contains(f.Company.RegisteredEmail, "@") || strings.HasPrefix(f.Company.RegisteredEmail, "@") || strings.HasSuffix(f.Company.RegisteredEmail, "@") {
		add("company.registeredEmail", "must look like an email address")
	}

	reviewDate, err := time.Parse("2006-01-02", f.Confirmation.ReviewDate)
	if err != nil {
		add("confirmation.reviewDate", "must be a valid YYYY-MM-DD date")
	} else if reviewDate.After(dateOnly(now)) {
		add("confirmation.reviewDate", "must not be in the future (CS01 ReviewDate rule)")
	}

	if f.DateSigned != "" {
		signed, err := time.Parse("2006-01-02", f.DateSigned)
		if err != nil {
			add("dateSigned", "must be a valid YYYY-MM-DD date")
		} else if signed.After(dateOnly(now)) {
			add("dateSigned", "must not be in the future")
		} else if err == nil && !reviewDate.IsZero() && signed.Before(reviewDate) {
			add("dateSigned", "must be on or after the confirmation review date")
		}
	}
	if f.SubmissionNumber != "" && !submissionNoRE.MatchString(f.SubmissionNumber) {
		add("submissionNumber", "must be exactly 6 alphanumeric characters")
	}
	if f.TransactionID != "" && !transactionIDRE.MatchString(f.TransactionID) {
		add("transactionId", "must be 1-32 uppercase hexadecimal characters (GovTalk TransactionID)")
	}

	if f.Confirmation.DTR5Applies && !f.Confirmation.TradingOnMarket {
		add("confirmation.dtr5Applies", "must be false when tradingOnMarket is false")
	}
	if !f.Confirmation.AcceptLawfulPurposeStatement {
		add("confirmation.acceptLawfulPurposeStatement", "must be true for a valid CS01")
	}
	if !f.Confirmation.StateConfirmation {
		add("confirmation.stateConfirmation", "must be true for a valid CS01")
	}

	if f.StatementOfCapital.Currency == "" {
		add("statementOfCapital.currency", "required")
	} else if !currencyRE.MatchString(f.StatementOfCapital.Currency) {
		add("statementOfCapital.currency", "must be a 3-letter ISO currency code, for example GBP")
	}
	totalUnpaid, err := positiveOrZeroDecimal(f.StatementOfCapital.TotalAmountUnpaid)
	if err != nil {
		add("statementOfCapital.totalAmountUnpaid", err.Error())
	}
	totalShares, err := positiveDecimal(f.StatementOfCapital.TotalNumberOfIssuedShares)
	if err != nil {
		add("statementOfCapital.totalNumberOfIssuedShares", err.Error())
	}
	totalNominal, err := positiveDecimal(f.StatementOfCapital.TotalAggregateNominalValue)
	if err != nil {
		add("statementOfCapital.totalAggregateNominalValue", err.Error())
	}
	if len(f.StatementOfCapital.Shares) == 0 {
		add("statementOfCapital.shares", "at least one share class is required")
	}
	sumShares := new(big.Rat)
	sumNominal := new(big.Rat)
	sumUnpaid := new(big.Rat)
	for i, s := range f.StatementOfCapital.Shares {
		p := fmt.Sprintf("statementOfCapital.shares[%d]", i)
		if s.Class == "" {
			add(p+".class", "required")
		} else if len(s.Class) > 50 {
			add(p+".class", "must be at most 50 characters")
		}
		if s.PrescribedParticulars == "" {
			add(p+".prescribedParticulars", "required")
		} else if len(s.PrescribedParticulars) > 4000 {
			add(p+".prescribedParticulars", "must be at most 4000 characters")
		}
		num, err := positiveDecimal(s.Number)
		if err != nil {
			add(p+".number", err.Error())
		} else {
			sumShares.Add(sumShares, num)
		}
		agg, err := positiveDecimal(s.AggregateNominalValue)
		if err != nil {
			add(p+".aggregateNominalValue", err.Error())
		} else {
			sumNominal.Add(sumNominal, agg)
		}
		if s.NominalValuePerShare != "" {
			nominal, err := positiveDecimal(s.NominalValuePerShare)
			if err != nil {
				add(p+".nominalValuePerShare", err.Error())
			} else if num != nil {
				expected := new(big.Rat).Mul(nominal, num)
				if agg != nil && expected.Cmp(agg) != 0 {
					add(p+".aggregateNominalValue", "must equal number x nominalValuePerShare")
				}
			}
		}
		if s.AmountPaidPerShare != "" || s.AmountUnpaidPerShare != "" {
			paid, err := positiveOrZeroDecimal(s.AmountPaidPerShare)
			if err != nil {
				add(p+".amountPaidPerShare", err.Error())
			}
			unpaid, err := positiveOrZeroDecimal(s.AmountUnpaidPerShare)
			if err != nil {
				add(p+".amountUnpaidPerShare", err.Error())
			}
			if nominal, err := positiveDecimal(s.NominalValuePerShare); err == nil && paid != nil && unpaid != nil {
				if new(big.Rat).Add(paid, unpaid).Cmp(nominal) != 0 {
					add(p+".amountPaidPerShare", "paid + unpaid per share must equal nominalValuePerShare")
				}
			}
			if unpaid != nil && num != nil {
				sumUnpaid.Add(sumUnpaid, new(big.Rat).Mul(unpaid, num))
			}
		}
	}
	if totalShares != nil && len(f.StatementOfCapital.Shares) > 0 && sumShares.Cmp(totalShares) != 0 {
		add("statementOfCapital.totalNumberOfIssuedShares", "must equal the sum of share-class numbers")
	}
	if totalNominal != nil && len(f.StatementOfCapital.Shares) > 0 && sumNominal.Cmp(totalNominal) != 0 {
		add("statementOfCapital.totalAggregateNominalValue", "must equal the sum of share-class aggregate nominal values")
	}
	if totalUnpaid != nil && len(f.StatementOfCapital.Shares) > 0 {
		// Only compare when every share supplied per-share unpaid data.
		allUnpaidProvided := true
		for _, s := range f.StatementOfCapital.Shares {
			if strings.TrimSpace(s.AmountUnpaidPerShare) == "" {
				allUnpaidProvided = false
				break
			}
		}
		if allUnpaidProvided && sumUnpaid.Cmp(totalUnpaid) != 0 {
			add("statementOfCapital.totalAmountUnpaid", "must equal the sum of unpaid amounts")
		}
	}

	if len(f.Shareholdings) == 0 {
		add("shareholdings", "at least one shareholding is required")
	}
	classShares := map[string]*big.Rat{}
	for _, s := range f.StatementOfCapital.Shares {
		if n, err := positiveDecimal(s.Number); err == nil {
			classShares[strings.ToUpper(s.Class)] = n
		}
	}
	for i, h := range f.Shareholdings {
		p := fmt.Sprintf("shareholdings[%d]", i)
		if h.ShareClass == "" {
			add(p+".shareClass", "required")
		}
		held, err := positiveOrZeroDecimal(h.NumberHeld)
		if err != nil {
			add(p+".numberHeld", err.Error())
		} else if n := classShares[strings.ToUpper(h.ShareClass)]; n != nil && held.Cmp(n) > 0 {
			add(p+".numberHeld", "must not exceed the number of issued shares in that class")
		}
		if len(h.Shareholders) == 0 {
			add(p+".shareholders", "at least one shareholder is required")
		} else if len(h.Shareholders) > 10 {
			add(p+".shareholders", "at most 10 shareholders per shareholding")
		}
		for j, sh := range h.Shareholders {
			sp := fmt.Sprintf("%s.shareholders[%d]", p, j)
			if sh.Surname == "" {
				add(sp+".surname", "required")
			} else if len(sh.Surname) > 160 {
				add(sp+".surname", "must be at most 160 characters")
			}
			if sh.Forename == "" {
				add(sp+".forename", "required")
			} else if len(sh.Forename) > 50 {
				add(sp+".forename", "must be at most 50 characters")
			}
		}
	}
	return errs
}

func dateOnly(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func positiveDecimal(s string) (*big.Rat, error) {
	r, err := parseDecimal(s)
	if err != nil {
		return nil, err
	}
	if r.Sign() <= 0 {
		return nil, errors.New("must be greater than zero")
	}
	return r, nil
}

func positiveOrZeroDecimal(s string) (*big.Rat, error) {
	r, err := parseDecimal(s)
	if err != nil {
		return nil, err
	}
	if r.Sign() < 0 {
		return nil, errors.New("must not be negative")
	}
	return r, nil
}

func parseDecimal(s string) (*big.Rat, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, errors.New("required")
	}
	if !decimalRE.MatchString(s) {
		return nil, errors.New("must be a decimal number with at most 6 fractional digits")
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, errors.New("is not a valid decimal number")
	}
	return r, nil
}

func newSubmissionNumber() (string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	out := make([]byte, 6)
	for i := range out {
		out[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(out), nil
}

func randomTransactionID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return fmt.Sprintf("%X", b), nil
}
