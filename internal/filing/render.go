package filing

import (
	"crypto/md5"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kenny000666-apps/ch-filing-portal/config"
)

// Published Companies House XML Gateway details. These are taken from the
// Companies House technical interface specification (TIS v5.3) and the schema
// status page:
//
//	https://xmlgw.companieshouse.gov.uk/v1-0/xmlgw/Gateway
//	http://xmlgw.companieshouse.gov.uk/v1-0/schema/forms/ConfirmationStatement-v1-3.xsd
//	http://xmlgw.companieshouse.gov.uk/v1-0/schema/forms/FormSubmission-v2-11.xsd
//	http://xmlgw.companieshouse.gov.uk/v1-0/schema/Egov_ch.xsd
const (
	govTalkNamespace         = "http://www.govtalk.gov.uk/schemas/govtalk/govtalkheader"
	formSubmissionNamespace  = "http://xmlgw.companieshouse.gov.uk/Header"
	confirmationNamespace    = "http://xmlgw.companieshouse.gov.uk"
	formIdentifier           = "ConfirmationStatement"
	placeholderAuthCode      = "__CH_AUTH_CODE__"
	placeholderPresenterID   = "__CH_PRESENTER_ID__"
	placeholderPresenterAuth = "__CH_PRESENTER_AUTH_CODE__"
	placeholderPackageRef    = "__CH_PACKAGE_REFERENCE__"
)

// RenderOptions controls optional presentation behaviour.
type RenderOptions struct {
	// RedactSecrets replaces credential values with [redacted] in the rendered
	// document. It is used by the browser review view; the default API mode
	// returns the exact document that would be transmitted.
	RedactSecrets bool
}

// Render builds the exact GovTalk envelope and CS01 FormSubmission for the
// supplied payload. Missing credentials are rendered as clearly-marked
// placeholders and reported in the returned placeholder list; preview works
// before credentials are configured. Submit must validate credentials first.
//
// The published TIS requires the presenter ID and presenter authentication
// code to be lower-case MD5 hashes in <SenderID> and <Authentication><Value>.
func Render(
	f config.Filing,
	rt config.Runtime,
	creds Credentials,
	now time.Time,
	random io.Reader,
	opts RenderOptions,
) ([]byte, []string, error) {
	if random == nil {
		random = rand.Reader
	}

	placeholders := map[string]bool{}
	addPlaceholder := func(path string) { placeholders[path] = true }

	companyAuth := strings.TrimSpace(creds.CompanyAuthCode)
	if companyAuth == "" {
		companyAuth = placeholderAuthCode
		addPlaceholder("credentials." + EnvAuthCode)
	} else if opts.RedactSecrets {
		companyAuth = "[redacted]"
	}

	senderID := ""
	if strings.TrimSpace(creds.PresenterID) == "" {
		senderID = placeholderPresenterID
		addPlaceholder("credentials." + EnvPresenterID)
	} else {
		senderID = md5Hex(creds.PresenterID)
		if opts.RedactSecrets {
			senderID = "[redacted]"
		}
	}

	authValue := ""
	if strings.TrimSpace(creds.PresenterAuthCode) == "" {
		authValue = placeholderPresenterAuth
		addPlaceholder("credentials." + EnvPresenterAuthCode)
	} else {
		authValue = md5Hex(creds.PresenterAuthCode)
		if opts.RedactSecrets {
			authValue = "[redacted]"
		}
	}

	packageRef := strings.TrimSpace(rt.PackageReference)
	if packageRef == "" || config.IsPlaceholder(packageRef) {
		packageRef = placeholderPackageRef
		addPlaceholder("runtime.packageReference")
	}

	for _, p := range PayloadPlaceholders(f) {
		addPlaceholder(p)
	}

	transactionID, err := newTransactionID(now, random)
	if err != nil {
		return nil, nil, fmt.Errorf("generate TransactionID: %w", err)
	}
	submissionNumber, err := randomHex(random, 3, true)
	if err != nil {
		return nil, nil, fmt.Errorf("generate SubmissionNumber: %w", err)
	}

	tradingOnMarket := f.Declarations.TradingOnMarket
	dtr5Applies := f.Declarations.DTR5Applies

	inner := formSubmissionXML{
		XMLNS: formSubmissionNamespace,
		FormHeader: formHeaderXML{
			CompanyNumber:             clean(f.Company.Number),
			CompanyName:               clean(f.Company.Name),
			CompanyAuthenticationCode: companyAuth,
			PackageReference:          packageRef,
			FormIdentifier:            formIdentifier,
			SubmissionNumber:          submissionNumber,
		},
		DateSigned: now.UTC().Format("2006-01-02"),
		Form: formXML{
			ConfirmationStatement: confirmationStatementXML{
				XMLNS:                        confirmationNamespace,
				TradingOnMarket:              &tradingOnMarket,
				DTR5Applies:                  &dtr5Applies,
				ReviewDate:                   clean(f.Company.ConfirmationDate),
				SICCodes:                     sicCodesXML{Codes: cleanAll(f.Company.SICCodes)},
				StatementOfCapital:           statementOfCapitalXMLFrom(f.StatementOfCapital),
				Shareholdings:                shareholdingsXMLFrom(f.Shareholders),
				RegisteredEmailAddress:       clean(f.Company.RegisteredEmail),
				AcceptLawfulPurposeStatement: strconv.FormatBool(f.Declarations.AcceptLawfulPurposeStatement),
				StateConfirmation:            strconv.FormatBool(f.Declarations.StateConfirmation),
			},
		},
	}

	innerBytes, err := xml.MarshalIndent(inner, "", "  ")
	if err != nil {
		return nil, nil, fmt.Errorf("marshal CS01 FormSubmission: %w", err)
	}

	doc := govTalkMessageXML{
		XMLNS:           govTalkNamespace,
		EnvelopeVersion: "2.0",
		Header: govTalkHeaderXML{
			MessageDetails: messageDetailsXML{
				Class:         formIdentifier,
				Qualifier:     "request",
				TransactionID: transactionID,
			},
			SenderDetails: senderDetailsXML{
				IDAuthentication: idAuthenticationXML{
					SenderID: senderID,
					Authentication: authenticationXML{
						Method: "clear",
						Value:  authValue,
					},
				},
				EmailAddress: clean(rt.PresenterEmail),
			},
		},
		GovTalkDetails: govTalkDetailsXML{Keys: keysXML{}},
		Body: govTalkBodyXML{
			Inner: "\n" + indentLines(string(innerBytes), "    ") + "\n  ",
		},
	}
	if rt.GatewayTest {
		doc.Header.MessageDetails.GatewayTest = 1
	}

	out, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, nil, fmt.Errorf("marshal GovTalk envelope: %w", err)
	}
	out = append([]byte(xml.Header), out...)
	out = append(out, '\n')

	list := make([]string, 0, len(placeholders))
	for p := range placeholders {
		list = append(list, p)
	}
	sort.Strings(list)
	return out, list, nil
}

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

// newTransactionID allocates a 32-character upper-case hex identifier. The TIS
// requires the TransactionID to be unique and, where possible, greater than the
// previous one, so the high 64 bits carry the UTC Unix nanosecond timestamp and
// the low 64 bits are random to avoid collisions within the same nanosecond or
// across process restarts.
func newTransactionID(now time.Time, r io.Reader) (string, error) {
	var suffix [8]byte
	if _, err := io.ReadFull(r, suffix[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf(
		"%016X%016X",
		uint64(now.UTC().UnixNano()),
		binary.BigEndian.Uint64(suffix[:]),
	), nil
}

func randomHex(r io.Reader, n int, upper bool) (string, error) {
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return "", err
	}
	s := hex.EncodeToString(b)
	if upper {
		s = strings.ToUpper(s)
	}
	return s, nil
}

func clean(s string) string { return strings.TrimSpace(s) }

func cleanAll(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = clean(s)
	}
	return out
}

func indentLines(s, prefix string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if line != "" {
			lines[i] = prefix + line
		}
	}
	return strings.Join(lines, "\n")
}

// --- XML shapes (published element names) ---

type govTalkMessageXML struct {
	XMLName         xml.Name          `xml:"GovTalkMessage"`
	XMLNS           string            `xml:"xmlns,attr"`
	EnvelopeVersion string            `xml:"EnvelopeVersion"`
	Header          govTalkHeaderXML  `xml:"Header"`
	GovTalkDetails  govTalkDetailsXML `xml:"GovTalkDetails"`
	Body            govTalkBodyXML    `xml:"Body"`
}

type govTalkHeaderXML struct {
	MessageDetails messageDetailsXML `xml:"MessageDetails"`
	SenderDetails  senderDetailsXML  `xml:"SenderDetails"`
}

type messageDetailsXML struct {
	Class         string `xml:"Class"`
	Qualifier     string `xml:"Qualifier"`
	TransactionID string `xml:"TransactionID"`
	GatewayTest   int    `xml:"GatewayTest,omitempty"`
}

type senderDetailsXML struct {
	IDAuthentication idAuthenticationXML `xml:"IDAuthentication"`
	EmailAddress     string              `xml:"EmailAddress,omitempty"`
}

type idAuthenticationXML struct {
	SenderID       string            `xml:"SenderID"`
	Authentication authenticationXML `xml:"Authentication"`
}

type authenticationXML struct {
	Method string `xml:"Method"`
	Value  string `xml:"Value"`
}

type govTalkDetailsXML struct {
	Keys keysXML `xml:"Keys"`
}

type keysXML struct{}

type govTalkBodyXML struct {
	Inner string `xml:",innerxml"`
}

type formSubmissionXML struct {
	XMLName    xml.Name      `xml:"FormSubmission"`
	XMLNS      string        `xml:"xmlns,attr"`
	FormHeader formHeaderXML `xml:"FormHeader"`
	DateSigned string        `xml:"DateSigned"`
	Form       formXML       `xml:"Form"`
}

type formHeaderXML struct {
	CompanyNumber             string `xml:"CompanyNumber"`
	CompanyName               string `xml:"CompanyName"`
	CompanyAuthenticationCode string `xml:"CompanyAuthenticationCode"`
	PackageReference          string `xml:"PackageReference"`
	FormIdentifier            string `xml:"FormIdentifier"`
	SubmissionNumber          string `xml:"SubmissionNumber"`
}

type formXML struct {
	ConfirmationStatement confirmationStatementXML
}

type confirmationStatementXML struct {
	XMLName                      xml.Name              `xml:"ConfirmationStatement"`
	XMLNS                        string                `xml:"xmlns,attr"`
	TradingOnMarket              *bool                 `xml:"TradingOnMarket,omitempty"`
	DTR5Applies                  *bool                 `xml:"DTR5Applies,omitempty"`
	ReviewDate                   string                `xml:"ReviewDate"`
	SICCodes                     sicCodesXML           `xml:"SICCodes"`
	StatementOfCapital           statementOfCapitalXML `xml:"StatementOfCapital"`
	Shareholdings                []shareholdingXML     `xml:"Shareholdings"`
	RegisteredEmailAddress       string                `xml:"RegisteredEmailAddress"`
	AcceptLawfulPurposeStatement string                `xml:"AcceptLawfulPurposeStatement"`
	StateConfirmation            string                `xml:"StateConfirmation"`
}

type sicCodesXML struct {
	Codes []string `xml:"SICCode"`
}

type statementOfCapitalXML struct {
	Capital capitalXML `xml:"Capital"`
}

type capitalXML struct {
	TotalAmountUnpaid          string     `xml:"TotalAmountUnpaid"`
	TotalNumberOfIssuedShares  string     `xml:"TotalNumberOfIssuedShares"`
	ShareCurrency              string     `xml:"ShareCurrency"`
	TotalAggregateNominalValue string     `xml:"TotalAggregateNominalValue"`
	Shares                     []shareXML `xml:"Shares"`
}

type shareXML struct {
	ShareClass            string `xml:"ShareClass"`
	PrescribedParticulars string `xml:"PrescribedParticulars"`
	NumShares             string `xml:"NumShares"`
	AggregateNominalValue string `xml:"AggregateNominalValue"`
}

type shareholdingXML struct {
	ShareClass   string           `xml:"ShareClass"`
	NumberHeld   string           `xml:"NumberHeld"`
	Shareholders []shareholderXML `xml:"Shareholders"`
}

type shareholderXML struct {
	Name nameXML `xml:"Name"`
}

type nameXML struct {
	Surname  string `xml:"Surname"`
	Forename string `xml:"Forename,omitempty"`
}

func statementOfCapitalXMLFrom(soc config.StatementOfCapital) statementOfCapitalXML {
	shares := make([]shareXML, len(soc.Shares))
	for i, s := range soc.Shares {
		shares[i] = shareXML{
			ShareClass:            clean(s.ShareClass),
			PrescribedParticulars: clean(s.PrescribedParticulars),
			NumShares:             clean(s.NumShares),
			AggregateNominalValue: clean(s.AggregateNominalValue),
		}
	}
	return statementOfCapitalXML{
		Capital: capitalXML{
			TotalAmountUnpaid:          clean(soc.TotalAmountUnpaid),
			TotalNumberOfIssuedShares:  clean(soc.TotalNumberOfIssuedShares),
			ShareCurrency:              clean(soc.Currency),
			TotalAggregateNominalValue: clean(soc.TotalAggregateNominalValue),
			Shares:                     shares,
		},
	}
}

func shareholdingsXMLFrom(in []config.Shareholder) []shareholdingXML {
	out := make([]shareholdingXML, len(in))
	for i, sh := range in {
		out[i] = shareholdingXML{
			ShareClass: clean(sh.ShareClass),
			NumberHeld: clean(sh.NumberHeld),
			Shareholders: []shareholderXML{{
				Name: nameXML{
					Surname:  clean(sh.Name.Surname),
					Forename: clean(sh.Name.Forename),
				},
			}},
		}
	}
	return out
}
