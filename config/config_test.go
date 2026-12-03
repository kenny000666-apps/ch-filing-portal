package config

import (
	"testing"
)

func TestDefaultMatchesBrief(t *testing.T) {
	cfg, err := Default()
	if err != nil {
		t.Fatalf("Default() error: %v", err)
	}

	checks := []struct {
		name string
		got  any
		want any
	}{
		{"company name", cfg.Filing.Company.Name, "MAKEMYIDEA LIMITED"},
		{"company number", cfg.Filing.Company.Number, "15325837"},
		{"confirmation date", cfg.Filing.Company.ConfirmationDate, "2026-12-03"},
		{"registered office premise", cfg.Filing.Company.RegisteredOffice.Premise, "Suite 213"},
		{"registered office street", cfg.Filing.Company.RegisteredOffice.Street, "Ruskin Avenue"},
		{"registered office post town", cfg.Filing.Company.RegisteredOffice.PostTown, "Welling"},
		{"registered office country", cfg.Filing.Company.RegisteredOffice.Country, "England"},
		{"registered office postcode", cfg.Filing.Company.RegisteredOffice.Postcode, "DA16 3QQ"},
		{"registered email", cfg.Filing.Company.RegisteredEmail, "Ken@makemyidea.co.uk"},
		{"currency", cfg.Filing.StatementOfCapital.Currency, "GBP"},
		{"total unpaid", cfg.Filing.StatementOfCapital.TotalAmountUnpaid, "0.00"},
		{"issued shares", cfg.Filing.StatementOfCapital.TotalNumberOfIssuedShares, "1"},
		{"aggregate nominal", cfg.Filing.StatementOfCapital.TotalAggregateNominalValue, "1.00"},
		{"share class", cfg.Filing.StatementOfCapital.Shares[0].ShareClass, "ORDINARY"},
		{"share nominal", cfg.Filing.StatementOfCapital.Shares[0].AggregateNominalValue, "1.00"},
		{"share paid", cfg.Filing.StatementOfCapital.Shares[0].AmountPaidPerShare, "1.00"},
		{"share unpaid", cfg.Filing.StatementOfCapital.Shares[0].AmountUnpaidPerShare, "0.00"},
		{"shareholder surname", cfg.Filing.Shareholders[0].Name.Surname, "TSE"},
		{"shareholder forename", cfg.Filing.Shareholders[0].Name.Forename, "KEI WIA KENNETH"},
		{"shareholder held", cfg.Filing.Shareholders[0].NumberHeld, "1"},
		{"psc notified", cfg.Filing.PSC[0].NotifiedOn, "2023-12-04"},
		{"director appointed", cfg.Filing.Directors[0].AppointedOn, "2023-12-04"},
		{"state confirmation", cfg.Filing.Declarations.StateConfirmation, true},
		{"lawful purpose", cfg.Filing.Declarations.AcceptLawfulPurposeStatement, true},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %#v, want %#v", c.name, c.got, c.want)
		}
	}

	if got, want := len(cfg.Filing.Company.SICCodes), 3; got != want {
		t.Fatalf("SIC code count = %d, want %d", got, want)
	}
	for i, want := range []string{"18129", "62012", "77390"} {
		if got := cfg.Filing.Company.SICCodes[i]; got != want {
			t.Errorf("SICCodes[%d] = %q, want %q", i, got, want)
		}
	}
	if got, want := len(cfg.Filing.PSC[0].NaturesOfControl), 3; got != want {
		t.Errorf("nature of control count = %d, want %d", got, want)
	}
}

func TestParseRejectsUnknownFields(t *testing.T) {
	_, err := Parse([]byte(`{"filing":{"company":{"name":"X","typo":true}},"runtime":{"gatewayURL":"https://example.test"}}`))
	if err == nil {
		t.Fatal("Parse() accepted an unknown field")
	}
}

func TestWithEnvOverrides(t *testing.T) {
	cfg, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"CH_PACKAGE_REFERENCE": "4321",
		"CH_GATEWAY_URL":       "https://example.test/gateway",
		"CH_GATEWAY_TEST":      "true",
	}
	rt := cfg.Runtime.WithEnv(func(k string) string { return env[k] })
	if rt.PackageReference != "4321" {
		t.Errorf("PackageReference = %q", rt.PackageReference)
	}
	if rt.GatewayURL != "https://example.test/gateway" {
		t.Errorf("GatewayURL = %q", rt.GatewayURL)
	}
	if !rt.GatewayTest {
		t.Error("GatewayTest = false, want true")
	}
}

func TestIsPlaceholder(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"__CH_PACKAGE_REFERENCE__", true},
		{"__X__", true},
		{"", false},
		{"__", false},
		{"ORDINARY", false},
		{"__not-closed", false},
	}
	for _, tt := range tests {
		if got := IsPlaceholder(tt.in); got != tt.want {
			t.Errorf("IsPlaceholder(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}
