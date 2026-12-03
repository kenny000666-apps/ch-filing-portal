package main

import (
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
	"time"
)

var testNow = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

func loadTestConfig(t *testing.T) Config {
	t.Helper()
	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	return cfg
}

func TestEmbeddedConfigContainsSuppliedValues(t *testing.T) {
	cfg := loadTestConfig(t)
	f := cfg.Filing

	if f.Company.Name != "MAKEMYIDEA LIMITED" {
		t.Fatalf("company name = %q", f.Company.Name)
	}
	if f.Company.Number != "15325837" {
		t.Fatalf("company number = %q", f.Company.Number)
	}
	if f.Company.RegisteredEmail != "Ken@makemyidea.co.uk" {
		t.Fatalf("registered email = %q", f.Company.RegisteredEmail)
	}
	if got := strings.Join(f.Company.SICCodes, ","); got != "18129,62012,77390" {
		t.Fatalf("SIC codes = %q", got)
	}
	if f.Confirmation.ReviewDate != "2026-12-03" {
		t.Fatalf("review date = %q", f.Confirmation.ReviewDate)
	}
	if f.Confirmation.TradingOnMarket || f.Confirmation.DTR5Applies {
		t.Fatalf("expected private-company market flags to be false")
	}
	if !f.Confirmation.AcceptLawfulPurposeStatement || !f.Confirmation.StateConfirmation {
		t.Fatalf("mandatory confirmations must be true")
	}
	office := f.Company.RegisteredOffice
	if office.Premise != "Suite 213" || office.Street != "Ruskin Avenue" || office.PostTown != "Welling" || office.Country != "England" || office.Postcode != "DA16 3QQ" {
		t.Fatalf("unexpected registered office: %+v", office)
	}
	cap := f.StatementOfCapital
	if cap.Currency != "GBP" || cap.TotalAmountUnpaid != "0.00" || cap.TotalNumberOfIssuedShares != "1" || cap.TotalAggregateNominalValue != "1.00" {
		t.Fatalf("unexpected capital totals: %+v", cap)
	}
	if len(cap.Shares) != 1 {
		t.Fatalf("expected one share class, got %d", len(cap.Shares))
	}
	share := cap.Shares[0]
	if share.Class != "ORDINARY" || share.Number != "1" || share.AggregateNominalValue != "1.00" || share.NominalValuePerShare != "1.00" || share.AmountPaidPerShare != "1.00" || share.AmountUnpaidPerShare != "0.00" {
		t.Fatalf("unexpected share class: %+v", share)
	}
	if len(f.Shareholdings) != 1 || len(f.Shareholdings[0].Shareholders) != 1 {
		t.Fatalf("unexpected shareholdings: %+v", f.Shareholdings)
	}
	holder := f.Shareholdings[0].Shareholders[0]
	if holder.Surname != "TSE" || holder.Forename != "KEI WIA KENNETH" {
		t.Fatalf("unexpected shareholder: %+v", holder)
	}
	if len(f.RegisterContext.Directors) != 1 || f.RegisterContext.Directors[0].AppointedOn != "2023-12-04" {
		t.Fatalf("unexpected director context: %+v", f.RegisterContext.Directors)
	}
	if len(f.RegisterContext.PSCs) != 1 || len(f.RegisterContext.PSCs[0].NaturesOfControl) != 3 {
		t.Fatalf("unexpected PSC context: %+v", f.RegisterContext.PSCs)
	}
	if !cfg.Gateway.GatewayTest {
		t.Fatalf("embedded config should default to the test gateway")
	}
	if errs := f.Validate(testNow); len(errs) != 0 {
		t.Fatalf("embedded filing should validate, got %v", errs)
	}
}

func TestBuildFormXMLShapeAndOrder(t *testing.T) {
	cfg := loadTestConfig(t)
	prepared, errs, err := PrepareFiling(cfg.Filing, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(errs) != 0 {
		t.Fatalf("unexpected validation errors: %v", errs)
	}
	if prepared.DateSigned != "2026-12-03" {
		t.Fatalf("date signed = %q", prepared.DateSigned)
	}
	if len(prepared.SubmissionNumber) != 6 {
		t.Fatalf("submission number = %q", prepared.SubmissionNumber)
	}
	if len(prepared.TransactionID) != 32 {
		t.Fatalf("transaction id = %q", prepared.TransactionID)
	}

	form, err := BuildFormXML(prepared.Filing, prepared.DateSigned, prepared.SubmissionNumber, "0012", "AbCdEf", "ConfirmationStatement")
	if err != nil {
		t.Fatal(err)
	}
	s := string(form)

	for _, want := range []string{
		`<FormSubmission xmlns="http://xmlgw.companieshouse.gov.uk/Header"`,
		`<CompanyNumber>15325837</CompanyNumber>`,
		`<CompanyName>MAKEMYIDEA LIMITED</CompanyName>`,
		`<CompanyAuthenticationCode>AbCdEf</CompanyAuthenticationCode>`,
		`<PackageReference>0012</PackageReference>`,
		`<FormIdentifier>ConfirmationStatement</FormIdentifier>`,
		`<SubmissionNumber>` + prepared.SubmissionNumber + `</SubmissionNumber>`,
		`<DateSigned>2026-12-03</DateSigned>`,
		`<ConfirmationStatement xmlns="http://xmlgw.companieshouse.gov.uk"`,
		`<TradingOnMarket>false</TradingOnMarket>`,
		`<DTR5Applies>false</DTR5Applies>`,
		`<PSCExemptAsTradingOnRegulatedMarket>false</PSCExemptAsTradingOnRegulatedMarket>`,
		`<PSCExemptAsSharesAdmittedOnMarket>false</PSCExemptAsSharesAdmittedOnMarket>`,
		`<PSCExemptAsTradingOnUKRegulatedMarket>false</PSCExemptAsTradingOnUKRegulatedMarket>`,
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
	} {
		if !strings.Contains(s, want) {
			t.Errorf("form XML is missing %q\n%s", want, s)
		}
	}

	order := []string{
		"<TradingOnMarket>",
		"<DTR5Applies>",
		"<PSCExemptAsTradingOnRegulatedMarket>",
		"<PSCExemptAsSharesAdmittedOnMarket>",
		"<PSCExemptAsTradingOnUKRegulatedMarket>",
		"<ReviewDate>",
		"<SICCodes>",
		"<StatementOfCapital>",
		"<Shareholdings>",
		"<RegisteredEmailAddress>",
		"<AcceptLawfulPurposeStatement>",
		"<StateConfirmation>",
	}
	last := -1
	for _, needle := range order {
		idx := strings.Index(s, needle)
		if idx < 0 {
			t.Fatalf("missing %s", needle)
		}
		if idx <= last {
			t.Fatalf("element order is wrong at %s\n%s", needle, s)
		}
		last = idx
	}

	for _, forbidden := range []string{
		"RegisterContext",
		"NaturesOfControl",
		"Director",
		"AppointedOn",
		"Suite 213",
		"Ruskin Avenue",
		"DA16 3QQ",
	} {
		if strings.Contains(s, forbidden) {
			t.Errorf("register/context data %q must not be transmitted in CS01 v1.3:\n%s", forbidden, s)
		}
	}

	assertWellFormedXML(t, form)
}

func TestBuildFormXMLEscapesText(t *testing.T) {
	cfg := loadTestConfig(t)
	f := cfg.Filing
	f.Company.Name = `A & B <C> "D"`
	f.StatementOfCapital.Shares[0].PrescribedParticulars = `RIGHTS & <THINGS>`
	prepared, errs, err := PrepareFiling(f, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(errs) != 0 {
		t.Fatalf("unexpected validation errors: %v", errs)
	}
	form, err := BuildFormXML(prepared.Filing, prepared.DateSigned, prepared.SubmissionNumber, "0012", "AbCdEf", "ConfirmationStatement")
	if err != nil {
		t.Fatal(err)
	}
	s := string(form)
	if !strings.Contains(s, `A &amp; B &lt;C&gt; &#34;D&#34;`) {
		t.Fatalf("company name was not escaped:\n%s", s)
	}
	if !strings.Contains(s, `RIGHTS &amp; &lt;THINGS&gt;`) {
		t.Fatalf("prescribed particulars were not escaped:\n%s", s)
	}
	assertWellFormedXML(t, form)
}

func TestBuildSubmitEnvelopeUsesPublishedAuthScheme(t *testing.T) {
	cfg := loadTestConfig(t)
	prepared, errs, err := PrepareFiling(cfg.Filing, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	form, err := BuildFormXML(prepared.Filing, prepared.DateSigned, prepared.SubmissionNumber, "0012", "AbCdEf", "ConfirmationStatement")
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := BuildSubmitEnvelope(form, cfg.Gateway.Class, prepared.TransactionID, "900000000001", "presenter-secret-xyz", cfg.Gateway.SenderEmail, true)
	if err != nil {
		t.Fatal(err)
	}
	s := string(envelope)

	for _, want := range []string{
		`<GovTalkMessage xmlns="http://www.govtalk.gov.uk/CM/envelope"`,
		`<EnvelopeVersion>1.0</EnvelopeVersion>`,
		`<Class>ConfirmationStatement</Class>`,
		`<Qualifier>request</Qualifier>`,
		`<TransactionID>` + prepared.TransactionID + `</TransactionID>`,
		`<GatewayTest>1</GatewayTest>`,
		`<SenderID>` + md5Hex("900000000001") + `</SenderID>`,
		`<Method>clear</Method>`,
		`<Value>` + md5Hex("presenter-secret-xyz") + `</Value>`,
		`<EmailAddress>` + cfg.Gateway.SenderEmail + `</EmailAddress>`,
		`<GovTalkDetails>`,
		`<Keys/>`,
		`<Body>`,
		`<FormSubmission xmlns="http://xmlgw.companieshouse.gov.uk/Header"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("envelope is missing %q\n%s", want, s)
		}
	}

	if strings.Count(s, "<?xml") != 1 {
		t.Fatalf("envelope must contain exactly one XML declaration:\n%s", s)
	}
	if strings.Index(s, "<Body>") > strings.Index(s, "<FormSubmission") {
		t.Fatalf("FormSubmission must be inside Body")
	}
	assertWellFormedXML(t, envelope)
}

func TestPreviewEnvelopeRedactsSecrets(t *testing.T) {
	cfg := loadTestConfig(t)
	prepared, errs, err := PrepareFiling(cfg.Filing, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	form, err := BuildFormXML(prepared.Filing, prepared.DateSigned, prepared.SubmissionNumber, "0012", previewAuthCode, "ConfirmationStatement")
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := BuildPreviewEnvelope(form, cfg.Gateway.Class, prepared.TransactionID, cfg.Gateway.SenderEmail, true)
	if err != nil {
		t.Fatal(err)
	}
	preview := string(form) + string(envelope)
	for _, secret := range []string{"AbCdEf", "900000000001", "presenter-secret-xyz", md5Hex("900000000001"), md5Hex("presenter-secret-xyz")} {
		if strings.Contains(preview, secret) {
			t.Fatalf("preview leaked secret %q", secret)
		}
	}
	if !strings.Contains(preview, "REDACTED") {
		t.Fatalf("preview should contain explicit REDACTED placeholders")
	}
}

func TestPrepareFilingValidation(t *testing.T) {
	cfg := loadTestConfig(t)

	t.Run("fills blank per-submission values", func(t *testing.T) {
		prepared, errs, err := PrepareFiling(cfg.Filing, testNow)
		if err != nil {
			t.Fatal(err)
		}
		if len(errs) != 0 {
			t.Fatalf("errs = %v", errs)
		}
		if prepared.Filing.DateSigned != "2026-12-03" || prepared.DateSigned != "2026-12-03" {
			t.Fatalf("date signed = %q", prepared.DateSigned)
		}
		if !submissionNoRE.MatchString(prepared.SubmissionNumber) {
			t.Fatalf("generated submission number = %q", prepared.SubmissionNumber)
		}
		if !transactionIDRE.MatchString(prepared.TransactionID) {
			t.Fatalf("generated transaction id = %q", prepared.TransactionID)
		}
	})

	t.Run("reuses supplied values", func(t *testing.T) {
		f := cfg.Filing
		f.SubmissionNumber = "ABC123"
		f.TransactionID = "DEADBEEF"
		prepared, errs, err := PrepareFiling(f, testNow)
		if err != nil {
			t.Fatal(err)
		}
		if len(errs) != 0 {
			t.Fatalf("errs = %v", errs)
		}
		if prepared.SubmissionNumber != "ABC123" || prepared.TransactionID != "DEADBEEF" {
			t.Fatalf("prepared = %+v", prepared)
		}
	})

	t.Run("rejects short submission number", func(t *testing.T) {
		f := cfg.Filing
		f.SubmissionNumber = "AB"
		_, errs, _ := PrepareFiling(f, testNow)
		if !containsSubstring(errs, "submissionNumber") {
			t.Fatalf("expected submission number error, got %v", errs)
		}
	})

	t.Run("rejects lowercase transaction id", func(t *testing.T) {
		f := cfg.Filing
		f.TransactionID = "deadbeef"
		_, errs, _ := PrepareFiling(f, testNow)
		if !containsSubstring(errs, "transactionId") {
			t.Fatalf("expected transaction id error, got %v", errs)
		}
	})

	t.Run("rejects future review date", func(t *testing.T) {
		f := cfg.Filing
		f.Confirmation.ReviewDate = "2026-12-04"
		_, errs, _ := PrepareFiling(f, testNow)
		if !containsSubstring(errs, "reviewDate") {
			t.Fatalf("expected review date error, got %v", errs)
		}
	})

	t.Run("rejects signed before review", func(t *testing.T) {
		f := cfg.Filing
		f.DateSigned = "2026-12-02"
		_, errs, _ := PrepareFiling(f, testNow)
		if !containsSubstring(errs, "dateSigned") {
			t.Fatalf("expected dateSigned error, got %v", errs)
		}
	})

	t.Run("register context is optional because it is not transmitted", func(t *testing.T) {
		f := cfg.Filing
		f.RegisterContext = RegisterContext{}
		_, errs, err := PrepareFiling(f, testNow)
		if err != nil {
			t.Fatal(err)
		}
		if len(errs) != 0 {
			t.Fatalf("blank register context must not block a CS01: %v", errs)
		}
	})
}

func TestValidateCapitalAndShareholdings(t *testing.T) {
	cfg := loadTestConfig(t)
	cases := []struct {
		name   string
		mutate func(*Filing)
		want   string
	}{
		{
			name: "capital total mismatch",
			mutate: func(f *Filing) {
				f.StatementOfCapital.TotalAggregateNominalValue = "2.00"
			},
			want: "totalAggregateNominalValue",
		},
		{
			name: "shareholding exceeds issued class",
			mutate: func(f *Filing) {
				f.Shareholdings[0].NumberHeld = "2"
			},
			want: "numberHeld",
		},
		{
			name: "mandatory lawful purpose false",
			mutate: func(f *Filing) {
				f.Confirmation.AcceptLawfulPurposeStatement = false
			},
			want: "acceptLawfulPurposeStatement",
		},
		{
			name: "dtr5 without trading",
			mutate: func(f *Filing) {
				f.Confirmation.DTR5Applies = true
			},
			want: "dtr5Applies",
		},
		{
			name: "no sic codes",
			mutate: func(f *Filing) {
				f.Company.SICCodes = nil
			},
			want: "sicCodes",
		},
		{
			name: "empty share class",
			mutate: func(f *Filing) {
				f.StatementOfCapital.Shares[0].Class = ""
			},
			want: "class",
		},
		{
			name: "bad email",
			mutate: func(f *Filing) {
				f.Company.RegisteredEmail = "not-an-email"
			},
			want: "registeredEmail",
		},
		{
			name: "share total mismatch",
			mutate: func(f *Filing) {
				f.StatementOfCapital.TotalNumberOfIssuedShares = "2"
			},
			want: "totalNumberOfIssuedShares",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := deepCopyFiling(cfg.Filing)
			tc.mutate(&f)
			errs := f.Validate(testNow)
			if !containsSubstring(errs, tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, errs)
			}
		})
	}
}

func TestBuildFormXMLRejectsControlCharacters(t *testing.T) {
	cfg := loadTestConfig(t)
	f := cfg.Filing
	f.Company.Name = "BAD\x01NAME"
	prepared, errs, err := PrepareFiling(f, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(errs) != 0 {
		t.Fatalf("control character should be caught by the XML writer, not general validation: %v", errs)
	}
	_, err = BuildFormXML(prepared.Filing, prepared.DateSigned, prepared.SubmissionNumber, "0012", "AbCdEf", "ConfirmationStatement")
	if err == nil {
		t.Fatal("expected invalid XML character error")
	}
}

func deepCopyFiling(f Filing) Filing {
	out := f
	out.Company.SICCodes = append([]string(nil), f.Company.SICCodes...)
	out.StatementOfCapital.Shares = append([]Share(nil), f.StatementOfCapital.Shares...)
	out.Shareholdings = append([]Shareholding(nil), f.Shareholdings...)
	for i := range out.Shareholdings {
		out.Shareholdings[i].Shareholders = append([]Shareholder(nil), f.Shareholdings[i].Shareholders...)
	}
	out.RegisterContext.Directors = append([]Director(nil), f.RegisterContext.Directors...)
	out.RegisterContext.PSCs = append([]PSC(nil), f.RegisterContext.PSCs...)
	for i := range out.RegisterContext.PSCs {
		out.RegisterContext.PSCs[i].NaturesOfControl = append([]string(nil), f.RegisterContext.PSCs[i].NaturesOfControl...)
	}
	return out
}

func containsSubstring(errs []string, needle string) bool {
	for _, e := range errs {
		if strings.Contains(e, needle) {
			return true
		}
	}
	return false
}

func assertWellFormedXML(t *testing.T, b []byte) {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewReader(b))
	for {
		_, err := dec.Token()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatalf("XML is not well formed: %v\n%s", err, b)
		}
	}
}
