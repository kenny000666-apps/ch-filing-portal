package filing

import (
	"encoding/xml"
	"fmt"
	"strings"
	"testing"
	"time"
)

type repeatZero struct{}

func (repeatZero) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 0
	}
	return len(p), nil
}

func fullCredentials() Credentials {
	return Credentials{
		CompanyAuthCode:   "ABC123",
		PresenterID:       "PRESENTER1",
		PresenterAuthCode: "AUTHCODE1",
	}
}

func TestRenderPublishedStructure(t *testing.T) {
	f := validSubmission(t)
	doc, placeholders, err := Render(f, baseRuntime(), fullCredentials(), testNow(), repeatZero{}, RenderOptions{})
	if err != nil {
		t.Fatalf("Render() error: %v", err)
	}
	if len(placeholders) != 0 {
		t.Fatalf("Render() placeholders = %v, want none", placeholders)
	}
	text := string(doc)

	wants := []string{
		`<GovTalkMessage xmlns="http://www.govtalk.gov.uk/schemas/govtalk/govtalkheader">`,
		`<EnvelopeVersion>2.0</EnvelopeVersion>`,
		`<Class>ConfirmationStatement</Class>`,
		`<Qualifier>request</Qualifier>`,
		`<TransactionID>` + fmt.Sprintf("%016X", uint64(testNow().UnixNano())) + `0000000000000000</TransactionID>`,
		`<SenderID>` + md5Hex("PRESENTER1") + `</SenderID>`,
		`<Method>clear</Method>`,
		`<Value>` + md5Hex("AUTHCODE1") + `</Value>`,
		`<EmailAddress>Ken@makemyidea.co.uk</EmailAddress>`,
		`<GovTalkDetails>`,
		`<FormSubmission xmlns="http://xmlgw.companieshouse.gov.uk/Header">`,
		`<CompanyNumber>15325837</CompanyNumber>`,
		`<CompanyName>MAKEMYIDEA LIMITED</CompanyName>`,
		`<CompanyAuthenticationCode>ABC123</CompanyAuthenticationCode>`,
		`<PackageReference>9999</PackageReference>`,
		`<FormIdentifier>ConfirmationStatement</FormIdentifier>`,
		`<SubmissionNumber>000000</SubmissionNumber>`,
		`<DateSigned>2026-12-03</DateSigned>`,
		`<ConfirmationStatement xmlns="http://xmlgw.companieshouse.gov.uk">`,
		`<ReviewDate>2026-12-03</ReviewDate>`,
		`<SICCode>18129</SICCode>`,
		`<SICCode>62012</SICCode>`,
		`<SICCode>77390</SICCode>`,
		`<TotalAmountUnpaid>0.00</TotalAmountUnpaid>`,
		`<TotalNumberOfIssuedShares>1</TotalNumberOfIssuedShares>`,
		`<ShareCurrency>GBP</ShareCurrency>`,
		`<TotalAggregateNominalValue>1.00</TotalAggregateNominalValue>`,
		`<ShareClass>ORDINARY</ShareClass>`,
		`<NumShares>1</NumShares>`,
		`<AggregateNominalValue>1.00</AggregateNominalValue>`,
		`<NumberHeld>1</NumberHeld>`,
		`<Surname>TSE</Surname>`,
		`<Forename>KEI WIA KENNETH</Forename>`,
		`<RegisteredEmailAddress>Ken@makemyidea.co.uk</RegisteredEmailAddress>`,
		`<AcceptLawfulPurposeStatement>true</AcceptLawfulPurposeStatement>`,
		`<StateConfirmation>true</StateConfirmation>`,
	}
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("document is missing %q", want)
		}
	}

	// The CS01 v1-3 schema sequence puts these elements in a fixed order.
	order := []string{
		"<ReviewDate>", "<SICCodes>", "<StatementOfCapital>", "<Shareholdings>",
		"<RegisteredEmailAddress>", "<AcceptLawfulPurposeStatement>", "<StateConfirmation>",
	}
	prev := -1
	for _, tag := range order {
		idx := strings.Index(text, tag)
		if idx < 0 {
			t.Fatalf("missing ordered element %s", tag)
		}
		if idx <= prev {
			t.Errorf("%s is out of order", tag)
		}
		prev = idx
	}

	// Raw presenter credentials must never appear; only their MD5 values.
	for _, raw := range []string{"PRESENTER1", "AUTHCODE1"} {
		if strings.Contains(text, raw) {
			t.Errorf("raw presenter credential %q leaked into document", raw)
		}
	}

	// Review-only data must not be submitted in a CS01.
	for _, absent := range []string{"<PSC", "<Director", "Kei Wia Kenneth Tse"} {
		if strings.Contains(text, absent) {
			t.Errorf("review-only data %q unexpectedly present in submitted XML", absent)
		}
	}

	var probe struct {
		XMLName xml.Name
	}
	if err := xml.Unmarshal(doc, &probe); err != nil {
		t.Fatalf("rendered document is not well-formed XML: %v", err)
	}
	if probe.XMLName.Local != "GovTalkMessage" {
		t.Fatalf("root element = %q, want GovTalkMessage", probe.XMLName.Local)
	}
}

func TestRenderEscapesValues(t *testing.T) {
	f := validSubmission(t)
	f.Company.Name = `A & B <Ltd>`
	doc, _, err := Render(f, baseRuntime(), fullCredentials(), testNow(), repeatZero{}, RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	text := string(doc)
	if !strings.Contains(text, `<CompanyName>A &amp; B &lt;Ltd&gt;</CompanyName>`) {
		t.Fatalf("company name was not XML-escaped:\n%s", text)
	}
}

func TestRenderMissingCredentialsUsesPlaceholders(t *testing.T) {
	f := validSubmission(t)
	rt := baseRuntime()
	rt.PackageReference = ""
	doc, placeholders, err := Render(f, rt, Credentials{}, testNow(), repeatZero{}, RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	text := string(doc)
	for _, want := range []string{
		"credentials.CH_AUTH_CODE",
		"credentials.CH_PRESENTER_ID",
		"credentials.CH_PRESENTER_AUTH_CODE",
		"runtime.packageReference",
	} {
		if !contains(placeholders, want) {
			t.Errorf("placeholders = %v, missing %q", placeholders, want)
		}
	}
	for _, want := range []string{
		"<CompanyAuthenticationCode>__CH_AUTH_CODE__</CompanyAuthenticationCode>",
		"<SenderID>__CH_PRESENTER_ID__</SenderID>",
		"<Value>__CH_PRESENTER_AUTH_CODE__</Value>",
		"<PackageReference>__CH_PACKAGE_REFERENCE__</PackageReference>",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("document is missing placeholder %q", want)
		}
	}
}

func TestRenderRedactsCredentialsForBrowser(t *testing.T) {
	f := validSubmission(t)
	doc, _, err := Render(f, baseRuntime(), fullCredentials(), testNow(), repeatZero{}, RenderOptions{RedactSecrets: true})
	if err != nil {
		t.Fatal(err)
	}
	text := string(doc)
	for _, secret := range []string{"ABC123", md5Hex("PRESENTER1"), md5Hex("AUTHCODE1"), "PRESENTER1", "AUTHCODE1"} {
		if strings.Contains(text, secret) {
			t.Errorf("redacted document contains %q", secret)
		}
	}
	if got := strings.Count(text, "[redacted]"); got != 3 {
		t.Errorf("redacted marker count = %d, want 3", got)
	}
}

func TestRenderRejectsRandomSourceFailure(t *testing.T) {
	f := validSubmission(t)
	_, _, err := Render(f, baseRuntime(), fullCredentials(), testNow(), errReader{}, RenderOptions{})
	if err == nil {
		t.Fatal("Render() succeeded with a failing random source")
	}
}

func TestTransactionIDIsUpperHexAndIncreases(t *testing.T) {
	f := validSubmission(t)
	first, _, err := Render(f, baseRuntime(), fullCredentials(), testNow(), repeatZero{}, RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	later := testNow().Add(time.Nanosecond)
	second, _, err := Render(f, baseRuntime(), fullCredentials(), later, repeatZero{}, RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	firstID := transactionIDFrom(t, string(first))
	secondID := transactionIDFrom(t, string(second))

	if len(firstID) > 32 {
		t.Errorf("TransactionID %q is longer than 32 characters", firstID)
	}
	for _, r := range firstID {
		if !strings.ContainsRune("0123456789ABCDEF", r) {
			t.Fatalf("TransactionID %q contains non-upper-hex rune %q", firstID, r)
		}
	}
	if firstID >= secondID {
		t.Errorf("TransactionID did not increase: %q then %q", firstID, secondID)
	}
}

func transactionIDFrom(t *testing.T, doc string) string {
	t.Helper()
	const open, close = "<TransactionID>", "</TransactionID>"
	start := strings.Index(doc, open)
	if start < 0 {
		t.Fatal("document has no TransactionID")
	}
	start += len(open)
	end := strings.Index(doc[start:], close)
	if end < 0 {
		t.Fatal("TransactionID is not closed")
	}
	return doc[start : start+end]
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errTestRandom }

var errTestRandom = &testError{"entropy unavailable"}

type testError struct{ msg string }

func (e *testError) Error() string { return e.msg }

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
