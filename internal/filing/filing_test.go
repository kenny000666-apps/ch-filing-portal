package filing

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/kenny000666-apps/ch-filing-portal/config"
)

// TestPayloadConstructionFromConfig is table-driven: every row asserts one
// value that the payload builder must take from the embedded config file.
func TestPayloadConstructionFromConfig(t *testing.T) {
	f := baseFiling(t)

	tests := []struct {
		name string
		got  any
		want any
	}{
		{"company name", f.Company.Name, "MAKEMYIDEA LIMITED"},
		{"company number", f.Company.Number, "15325837"},
		{"confirmation date", f.Company.ConfirmationDate, "2026-12-03"},
		{"registered office", f.Company.RegisteredOffice, config.Address{
			Premise: "Suite 213", Street: "Ruskin Avenue", PostTown: "Welling",
			Country: "England", Postcode: "DA16 3QQ",
		}},
		{"sic codes", f.Company.SICCodes, []string{"18129", "62012", "77390"}},
		{"registered email", f.Company.RegisteredEmail, "Ken@makemyidea.co.uk"},
		{"capital currency", f.StatementOfCapital.Currency, "GBP"},
		{"capital unpaid", f.StatementOfCapital.TotalAmountUnpaid, "0.00"},
		{"capital shares", f.StatementOfCapital.TotalNumberOfIssuedShares, "1"},
		{"capital nominal", f.StatementOfCapital.TotalAggregateNominalValue, "1.00"},
		{"share class", f.StatementOfCapital.Shares[0].ShareClass, "ORDINARY"},
		{"share num", f.StatementOfCapital.Shares[0].NumShares, "1"},
		{"share nominal", f.StatementOfCapital.Shares[0].AggregateNominalValue, "1.00"},
		{"shareholder", f.Shareholders[0].Name, config.PersonName{Surname: "TSE", Forename: "KEI WIA KENNETH"}},
		{"shareholding", f.Shareholders[0].NumberHeld, "1"},
		{"psc name", f.PSC[0].Name, "Kei Wia Kenneth Tse"},
		{"psc notified", f.PSC[0].NotifiedOn, "2023-12-04"},
		{"psc natures", len(f.PSC[0].NaturesOfControl), 3},
		{"director name", f.Directors[0].Name, "TSE Kei Wia Kenneth"},
		{"director appointed", f.Directors[0].AppointedOn, "2023-12-04"},
		{"declarations", f.Declarations, config.Declarations{
			AcceptLawfulPurposeStatement: true,
			StateConfirmation:            true,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !reflect.DeepEqual(tt.got, tt.want) {
				t.Errorf("got %#v, want %#v", tt.got, tt.want)
			}
		})
	}
}

func TestPayloadJSONRoundTrip(t *testing.T) {
	f := validSubmission(t)
	data, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	var back config.Filing
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f, back) {
		t.Errorf("JSON round trip changed payload\n got: %#v\nwant: %#v", back, f)
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*config.Filing)
		wantErr string
	}{
		{"valid", func(*config.Filing) {}, ""},
		{"future confirmation date", func(f *config.Filing) {
			f.Company.ConfirmationDate = "2026-12-04"
		}, "must not be in the future"},
		{"bad company number", func(f *config.Filing) {
			f.Company.Number = "ABC"
		}, "company.number"},
		{"empty company name", func(f *config.Filing) {
			f.Company.Name = ""
		}, "company.name"},
		{"no sic codes", func(f *config.Filing) {
			f.Company.SICCodes = nil
		}, "at least one SIC code"},
		{"too many sic codes", func(f *config.Filing) {
			f.Company.SICCodes = []string{"1111", "2222", "3333", "4444", "5555"}
		}, "at most 4 SIC codes"},
		{"bad sic code", func(f *config.Filing) {
			f.Company.SICCodes[0] = "12"
		}, "company.sicCodes[0]"},
		{"bad email", func(f *config.Filing) {
			f.Company.RegisteredEmail = "not-an-email"
		}, "company.registeredEmail"},
		{"bad currency", func(f *config.Filing) {
			f.StatementOfCapital.Currency = "POUNDS"
		}, "statementOfCapital.currency"},
		{"zero issued shares", func(f *config.Filing) {
			f.StatementOfCapital.TotalNumberOfIssuedShares = "0"
		}, "greater than zero"},
		{"no share classes", func(f *config.Filing) {
			f.StatementOfCapital.Shares = nil
		}, "at least one share class"},
		{"empty prescribed particulars", func(f *config.Filing) {
			f.StatementOfCapital.Shares[0].PrescribedParticulars = ""
		}, "prescribedParticulars"},
		{"share class too long", func(f *config.Filing) {
			f.StatementOfCapital.Shares[0].ShareClass = strings.Repeat("A", 51)
		}, "at most 50 characters"},
		{"prescribed particulars too long", func(f *config.Filing) {
			f.StatementOfCapital.Shares[0].PrescribedParticulars = strings.Repeat("a", 4001)
		}, "at most 4000 characters"},
		{"forename too long", func(f *config.Filing) {
			f.Shareholders[0].Name.Forename = strings.Repeat("N", 51)
		}, "forename must be at most 50 characters"},
		{"zero share count", func(f *config.Filing) {
			f.StatementOfCapital.Shares[0].NumShares = "0"
		}, "greater than zero"},
		{"no shareholders", func(f *config.Filing) {
			f.Shareholders = nil
		}, "at least one shareholder"},
		{"unknown share class", func(f *config.Filing) {
			f.Shareholders[0].ShareClass = "PREFERENCE"
		}, "must match a share class"},
		{"blank shareholder surname", func(f *config.Filing) {
			f.Shareholders[0].Name.Surname = ""
		}, "name.surname"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := baseFiling(t)
			tt.mutate(&f)
			err := Validate(f, testNow())
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() error = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Validate() error = nil, want containing %q", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Validate() error = %q, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestValidateForSubmission(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*config.Filing)
		wantErr string
	}{
		{"ready", func(*config.Filing) {}, ""},
		{"prescribed particulars placeholder", func(f *config.Filing) {
			f.StatementOfCapital.Shares[0].PrescribedParticulars = "__PRESCRIBED_PARTICULARS__"
		}, "statementOfCapital.shares[0].prescribedParticulars"},
		{"state confirmation false", func(f *config.Filing) {
			f.Declarations.StateConfirmation = false
		}, "stateConfirmation must be true"},
		{"lawful purpose false", func(f *config.Filing) {
			f.Declarations.AcceptLawfulPurposeStatement = false
		}, "acceptLawfulPurposeStatement must be true"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := validSubmission(t)
			tt.mutate(&f)
			err := ValidateForSubmission(f, testNow())
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidateForSubmission() error = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("ValidateForSubmission() error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestPayloadPlaceholdersIncludeOnlySubmittedFields(t *testing.T) {
	f := baseFiling(t)
	f.PSC[0].NaturesOfControl[0] = "__STILL_A_PLACEHOLDER__"
	f.Directors[0].Name = "__DIRECTOR_PLACEHOLDER__"

	got := PayloadPlaceholders(f)
	want := []string{"statementOfCapital.shares[0].prescribedParticulars"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("PayloadPlaceholders() = %v, want %v (review-only data must not block submission)", got, want)
	}
}
