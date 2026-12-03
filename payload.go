package main

import (
	"bytes"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	formSubmissionNamespace = "http://xmlgw.companieshouse.gov.uk/Header"
	formsNamespace          = "http://xmlgw.companieshouse.gov.uk"
	govTalkNamespace        = "http://www.govtalk.gov.uk/CM/envelope"

	// Preview placeholders. They are deliberately not valid credential values:
	// the preview exists so a human can review the filing without the company
	// authentication code or presenter credentials ever reaching the browser.
	previewAuthCode         = "REDACTED"
	previewSenderID         = "REDACTED"
	previewAuthValue        = "REDACTED"
	previewPackageReference = "REQUIRED"
)

type PreparedFiling struct {
	Filing           Filing
	DateSigned       string
	SubmissionNumber string
	TransactionID    string
}

type Envelope struct {
	XML []byte
}

// PrepareFiling fills in the per-submission values and validates everything
// that will be emitted in the CS01. It does not require network credentials.
func PrepareFiling(f Filing, now time.Time) (PreparedFiling, []string, error) {
	f.normalize()
	if f.DateSigned == "" {
		f.DateSigned = dateOnly(now).Format("2006-01-02")
	}
	if f.SubmissionNumber == "" {
		n, err := newSubmissionNumber()
		if err != nil {
			return PreparedFiling{}, nil, fmt.Errorf("generate submission number: %w", err)
		}
		f.SubmissionNumber = n
	}
	txn := strings.TrimSpace(f.TransactionID)
	if txn == "" {
		var err error
		txn, err = randomTransactionID()
		if err != nil {
			return PreparedFiling{}, nil, fmt.Errorf("generate transaction id: %w", err)
		}
		f.TransactionID = txn
	}
	errs := f.Validate(now)
	return PreparedFiling{
		Filing:           f,
		DateSigned:       f.DateSigned,
		SubmissionNumber: f.SubmissionNumber,
		TransactionID:    txn,
	}, errs, nil
}

// BuildFormXML constructs the FormSubmission/ConfirmationStatement-v1-3 body.
// Element order follows the published XSD sequence. The root and the embedded
// ConfirmationStatement intentionally use the namespaces from the official
// Companies House examples.
func BuildFormXML(f Filing, dateSigned, submissionNumber, packageReference, authCode, formIdentifier string) ([]byte, error) {
	if err := validateXMLCharsFiling(f); err != nil {
		return nil, err
	}
	if strings.TrimSpace(dateSigned) == "" {
		return nil, fmt.Errorf("dateSigned is required")
	}
	if strings.TrimSpace(submissionNumber) == "" {
		return nil, fmt.Errorf("submissionNumber is required")
	}
	if strings.TrimSpace(packageReference) == "" {
		return nil, fmt.Errorf("packageReference is required")
	}
	if strings.TrimSpace(authCode) == "" {
		return nil, fmt.Errorf("company authentication code is required")
	}
	if strings.TrimSpace(formIdentifier) == "" {
		formIdentifier = "ConfirmationStatement"
	}
	for _, v := range []string{dateSigned, submissionNumber, packageReference, authCode, formIdentifier, f.Company.Number} {
		if err := validateXMLChars(v); err != nil {
			return nil, err
		}
	}

	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	x := &xmlBuilder{b: &b}
	x.open(0, "FormSubmission",
		`xmlns="`+formSubmissionNamespace+`"`,
		`xmlns:bs="`+formsNamespace+`"`,
		`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"`,
		`xsi:schemaLocation="`+formSubmissionNamespace+` http://xmlgw.companieshouse.gov.uk/v1-0/schema/forms/FormSubmission-v2-11.xsd"`)
	x.open(1, "FormHeader")
	x.text(2, "CompanyNumber", f.Company.Number)
	x.text(2, "CompanyName", f.Company.Name)
	x.text(2, "CompanyAuthenticationCode", authCode)
	x.text(2, "PackageReference", packageReference)
	x.text(2, "FormIdentifier", formIdentifier)
	x.text(2, "SubmissionNumber", submissionNumber)
	x.close(1, "FormHeader")
	x.text(1, "DateSigned", dateSigned)
	x.open(1, "Form")
	x.open(2, "ConfirmationStatement",
		`xmlns="`+formsNamespace+`"`,
		`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"`,
		`xsi:schemaLocation="`+formsNamespace+` http://xmlgw.companieshouse.gov.uk/v1-0/schema/forms/ConfirmationStatement-v1-3.xsd"`)

	x.text(3, "TradingOnMarket", strconv.FormatBool(f.Confirmation.TradingOnMarket))
	x.text(3, "DTR5Applies", strconv.FormatBool(f.Confirmation.DTR5Applies))
	x.text(3, "PSCExemptAsTradingOnRegulatedMarket", strconv.FormatBool(f.Confirmation.PSCExemptAsTradingOnRegulatedMarket))
	x.text(3, "PSCExemptAsSharesAdmittedOnMarket", strconv.FormatBool(f.Confirmation.PSCExemptAsSharesAdmittedOnMarket))
	x.text(3, "PSCExemptAsTradingOnUKRegulatedMarket", strconv.FormatBool(f.Confirmation.PSCExemptAsTradingOnUKRegulatedMarket))
	x.text(3, "ReviewDate", f.Confirmation.ReviewDate)

	x.open(3, "SICCodes")
	for _, sic := range f.Company.SICCodes {
		x.text(4, "SICCode", sic)
	}
	x.close(3, "SICCodes")

	x.open(3, "StatementOfCapital")
	x.open(4, "Capital")
	x.text(5, "TotalAmountUnpaid", f.StatementOfCapital.TotalAmountUnpaid)
	x.text(5, "TotalNumberOfIssuedShares", f.StatementOfCapital.TotalNumberOfIssuedShares)
	x.text(5, "ShareCurrency", f.StatementOfCapital.Currency)
	x.text(5, "TotalAggregateNominalValue", f.StatementOfCapital.TotalAggregateNominalValue)
	for _, s := range f.StatementOfCapital.Shares {
		x.open(5, "Shares")
		x.text(6, "ShareClass", s.Class)
		x.text(6, "PrescribedParticulars", s.PrescribedParticulars)
		x.text(6, "NumShares", s.Number)
		x.text(6, "AggregateNominalValue", s.AggregateNominalValue)
		x.close(5, "Shares")
	}
	x.close(4, "Capital")
	x.close(3, "StatementOfCapital")

	for _, h := range f.Shareholdings {
		x.open(3, "Shareholdings")
		x.text(4, "ShareClass", h.ShareClass)
		x.text(4, "NumberHeld", h.NumberHeld)
		for _, sh := range h.Shareholders {
			// ConfirmationStatement-v1-3.xsd allows up to 10 Shareholders
			// elements, each holding exactly one person Name.
			x.open(4, "Shareholders")
			x.open(5, "Name")
			x.text(6, "Surname", sh.Surname)
			x.text(6, "Forename", sh.Forename)
			x.close(5, "Name")
			x.close(4, "Shareholders")
		}
		x.close(3, "Shareholdings")
	}

	x.text(3, "RegisteredEmailAddress", f.Company.RegisteredEmail)
	x.text(3, "AcceptLawfulPurposeStatement", strconv.FormatBool(f.Confirmation.AcceptLawfulPurposeStatement))
	x.text(3, "StateConfirmation", strconv.FormatBool(f.Confirmation.StateConfirmation))
	x.close(2, "ConfirmationStatement")
	x.close(1, "Form")
	x.close(0, "FormSubmission")
	return b.Bytes(), nil
}

// BuildSubmitEnvelope wraps the exact FormSubmission in the GovTalk envelope
// described by the Companies House TIS. SenderID and Authentication/Value are
// lowercase MD5 hex digests, and Authentication/Method is "clear".
func BuildSubmitEnvelope(formXML []byte, class, transactionID, presenterID, presenterAuthCode, senderEmail string, gatewayTest bool) ([]byte, error) {
	if len(formXML) == 0 {
		return nil, fmt.Errorf("form XML is required")
	}
	if strings.TrimSpace(class) == "" {
		return nil, fmt.Errorf("envelope class is required")
	}
	if strings.TrimSpace(transactionID) == "" {
		return nil, fmt.Errorf("transaction ID is required")
	}
	if strings.TrimSpace(presenterID) == "" {
		return nil, fmt.Errorf("presenter ID is required")
	}
	if strings.TrimSpace(presenterAuthCode) == "" {
		return nil, fmt.Errorf("presenter authentication code is required")
	}
	return buildEnvelope(formXML, class, transactionID, md5Hex(presenterID), md5Hex(presenterAuthCode), senderEmail, gatewayTest)
}

// BuildPreviewEnvelope mirrors the real envelope shape but replaces all
// secrets with explicit REDACTED placeholders.
func BuildPreviewEnvelope(formXML []byte, class, transactionID, senderEmail string, gatewayTest bool) ([]byte, error) {
	if len(formXML) == 0 {
		return nil, fmt.Errorf("form XML is required")
	}
	if strings.TrimSpace(class) == "" {
		return nil, fmt.Errorf("envelope class is required")
	}
	if strings.TrimSpace(transactionID) == "" {
		return nil, fmt.Errorf("transaction ID is required")
	}
	return buildEnvelope(formXML, class, transactionID, previewSenderID, previewAuthValue, senderEmail, gatewayTest)
}

func buildEnvelope(formXML []byte, class, transactionID, senderID, authValue, senderEmail string, gatewayTest bool) ([]byte, error) {
	for _, v := range []string{class, transactionID, senderEmail} {
		if err := validateXMLChars(v); err != nil {
			return nil, err
		}
	}
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	x := &xmlBuilder{b: &b}
	x.open(0, "GovTalkMessage",
		`xmlns="`+govTalkNamespace+`"`,
		`xmlns:dsig="http://www.w3.org/2000/09/xmldsig#"`,
		`xmlns:gt="http://www.govtalk.gov.uk/CM/core"`,
		`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"`,
		`xsi:schemaLocation="`+govTalkNamespace+` http://xmlgw.companieshouse.gov.uk/v2-1/schema/Egov_ch-v2-0.xsd"`)
	x.text(1, "EnvelopeVersion", "1.0")
	x.open(1, "Header")
	x.open(2, "MessageDetails")
	x.text(3, "Class", class)
	x.text(3, "Qualifier", "request")
	x.text(3, "TransactionID", transactionID)
	if gatewayTest {
		// The Egov_ch-v2-0.xsd types GatewayTest as xsd:integer; the published
		// Companies House examples use 1. The TIS prose says "true", but that
		// value does not satisfy the published schema.
		x.text(3, "GatewayTest", "1")
	}
	x.close(2, "MessageDetails")
	x.open(2, "SenderDetails")
	x.open(3, "IDAuthentication")
	x.text(4, "SenderID", senderID)
	x.open(4, "Authentication")
	x.text(5, "Method", "clear")
	x.text(5, "Value", authValue)
	x.close(4, "Authentication")
	x.close(3, "IDAuthentication")
	if strings.TrimSpace(senderEmail) != "" {
		x.text(3, "EmailAddress", senderEmail)
	}
	x.close(2, "SenderDetails")
	x.close(1, "Header")
	x.open(1, "GovTalkDetails")
	x.empty(2, "Keys")
	x.close(1, "GovTalkDetails")
	x.open(1, "Body")
	b.Write(indentXML(formXML, 2))
	b.WriteByte('\n')
	x.close(1, "Body")
	x.close(0, "GovTalkMessage")
	return b.Bytes(), nil
}

// BuildStatusEnvelope builds the published GetSubmissionStatus request. The
// PresenterID in the body is the raw presenter ID; the SenderID in the header
// is its MD5 digest.
func BuildStatusEnvelope(submissionNumber, companyNumber, presenterID, presenterAuthCode, senderEmail, transactionID string, gatewayTest bool) ([]byte, error) {
	if strings.TrimSpace(presenterID) == "" {
		return nil, fmt.Errorf("presenter ID is required")
	}
	if strings.TrimSpace(presenterAuthCode) == "" {
		return nil, fmt.Errorf("presenter authentication code is required")
	}
	if strings.TrimSpace(submissionNumber) == "" && strings.TrimSpace(companyNumber) == "" {
		return nil, fmt.Errorf("submission number or company number is required")
	}
	if strings.TrimSpace(transactionID) == "" {
		return nil, fmt.Errorf("transaction ID is required")
	}

	var body bytes.Buffer
	bx := &xmlBuilder{b: &body}
	bx.open(0, "GetSubmissionStatus",
		`xmlns="`+formsNamespace+`"`,
		`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"`,
		`xsi:schemaLocation="`+formsNamespace+` http://xmlgw.companieshouse.gov.uk/v1-0/schema/forms/GetSubmissionStatus-v2-9.xsd"`)
	if strings.TrimSpace(submissionNumber) != "" {
		bx.text(1, "SubmissionNumber", submissionNumber)
	} else {
		bx.text(1, "CompanyNumber", companyNumber)
	}
	bx.text(1, "PresenterID", presenterID)
	bx.close(0, "GetSubmissionStatus")

	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	x := &xmlBuilder{b: &b}
	x.open(0, "GovTalkMessage",
		`xmlns="`+govTalkNamespace+`"`,
		`xmlns:dsig="http://www.w3.org/2000/09/xmldsig#"`,
		`xmlns:gt="http://www.govtalk.gov.uk/CM/core"`,
		`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"`,
		`xsi:schemaLocation="`+govTalkNamespace+` http://xmlgw.companieshouse.gov.uk/v2-1/schema/Egov_ch-v2-0.xsd"`)
	x.text(1, "EnvelopeVersion", "1.0")
	x.open(1, "Header")
	x.open(2, "MessageDetails")
	x.text(3, "Class", "GetSubmissionStatus")
	x.text(3, "Qualifier", "request")
	x.text(3, "TransactionID", transactionID)
	if gatewayTest {
		x.text(3, "GatewayTest", "1")
	}
	x.close(2, "MessageDetails")
	x.open(2, "SenderDetails")
	x.open(3, "IDAuthentication")
	x.text(4, "SenderID", md5Hex(presenterID))
	x.open(4, "Authentication")
	x.text(5, "Method", "clear")
	x.text(5, "Value", md5Hex(presenterAuthCode))
	x.close(4, "Authentication")
	x.close(3, "IDAuthentication")
	if strings.TrimSpace(senderEmail) != "" {
		x.text(3, "EmailAddress", senderEmail)
	}
	x.close(2, "SenderDetails")
	x.close(1, "Header")
	x.open(1, "GovTalkDetails")
	x.empty(2, "Keys")
	x.close(1, "GovTalkDetails")
	x.open(1, "Body")
	b.Write(indentXML(body.Bytes(), 2))
	b.WriteByte('\n')
	x.close(1, "Body")
	x.close(0, "GovTalkMessage")
	return b.Bytes(), nil
}

type xmlBuilder struct {
	b *bytes.Buffer
}

func (x *xmlBuilder) open(depth int, name string, attrs ...string) {
	x.b.WriteString(strings.Repeat("  ", depth))
	x.b.WriteByte('<')
	x.b.WriteString(name)
	for _, a := range attrs {
		x.b.WriteByte(' ')
		x.b.WriteString(a)
	}
	x.b.WriteString(">\n")
}

func (x *xmlBuilder) close(depth int, name string) {
	x.b.WriteString(strings.Repeat("  ", depth))
	x.b.WriteString("</")
	x.b.WriteString(name)
	x.b.WriteString(">\n")
}

func (x *xmlBuilder) empty(depth int, name string) {
	x.b.WriteString(strings.Repeat("  ", depth))
	x.b.WriteString("<")
	x.b.WriteString(name)
	x.b.WriteString("/>\n")
}

func (x *xmlBuilder) text(depth int, name, value string) {
	x.b.WriteString(strings.Repeat("  ", depth))
	x.b.WriteString("<")
	x.b.WriteString(name)
	x.b.WriteString(">")
	var escaped bytes.Buffer
	_ = xml.EscapeText(&escaped, []byte(value))
	x.b.Write(escaped.Bytes())
	x.b.WriteString("</")
	x.b.WriteString(name)
	x.b.WriteString(">\n")
}

func indentXML(in []byte, depth int) []byte {
	prefix := []byte(strings.Repeat("  ", depth))
	var out bytes.Buffer
	for _, line := range bytes.Split(in, []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		if bytes.HasPrefix(bytes.TrimSpace(line), []byte("<?xml")) {
			// An XML declaration is only valid at the start of a document.
			// The FormSubmission XML declaration must not be embedded inside
			// the GovTalk Body element.
			continue
		}
		out.Write(prefix)
		out.Write(line)
		out.WriteByte('\n')
	}
	return bytes.TrimRight(out.Bytes(), "\n")
}

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func validateXMLCharsFiling(f Filing) error {
	values := []string{
		f.Company.Name, f.Company.Number, f.Company.RegisteredEmail,
		f.Company.RegisteredOffice.Premise, f.Company.RegisteredOffice.Street,
		f.Company.RegisteredOffice.PostTown, f.Company.RegisteredOffice.County,
		f.Company.RegisteredOffice.Country, f.Company.RegisteredOffice.Postcode,
		f.Confirmation.ReviewDate, f.DateSigned, f.SubmissionNumber,
		f.StatementOfCapital.Currency, f.StatementOfCapital.TotalAmountUnpaid,
		f.StatementOfCapital.TotalNumberOfIssuedShares, f.StatementOfCapital.TotalAggregateNominalValue,
	}
	values = append(values, f.Company.SICCodes...)
	for _, s := range f.StatementOfCapital.Shares {
		values = append(values, s.Class, s.PrescribedParticulars, s.Number, s.AggregateNominalValue)
	}
	for _, h := range f.Shareholdings {
		values = append(values, h.ShareClass, h.NumberHeld)
		for _, sh := range h.Shareholders {
			values = append(values, sh.Surname, sh.Forename)
		}
	}
	for _, v := range values {
		if err := validateXMLChars(v); err != nil {
			return err
		}
	}
	return nil
}

func validateXMLChars(s string) error {
	for _, r := range s {
		if r == 0x9 || r == 0xA || r == 0xD {
			continue
		}
		if r < 0x20 {
			return fmt.Errorf("value contains a character that is not permitted in XML: U+%04X", r)
		}
	}
	return nil
}

// randomStatusTransactionID is separate for readability at call sites.
func randomStatusTransactionID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return strings.ToUpper(hex.EncodeToString(b)), nil
}
