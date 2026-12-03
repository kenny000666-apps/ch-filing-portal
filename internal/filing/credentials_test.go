package filing

import (
	"errors"
	"strings"
	"testing"
)

func TestCredentialValidationFailsClosed(t *testing.T) {
	tests := []struct {
		name  string
		creds Credentials
		want  string
	}{
		{
			name:  "missing company auth code",
			creds: Credentials{PresenterID: "P", PresenterAuthCode: "A"},
			want:  EnvAuthCode,
		},
		{
			name:  "missing presenter id",
			creds: Credentials{CompanyAuthCode: "C", PresenterAuthCode: "A"},
			want:  EnvPresenterID,
		},
		{
			name:  "missing presenter auth code",
			creds: Credentials{CompanyAuthCode: "C", PresenterID: "P"},
			want:  EnvPresenterAuthCode,
		},
		{
			name:  "all present",
			creds: Credentials{CompanyAuthCode: "C", PresenterID: "P", PresenterAuthCode: "A"},
			want:  "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.creds.Validate()
			if tt.want == "" {
				if err != nil {
					t.Fatalf("Validate() error = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Validate() error = nil, want naming %s", tt.want)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Validate() error = %q, want naming %s", err, tt.want)
			}
			var missing *MissingCredentialError
			if !errors.As(err, &missing) {
				t.Fatalf("error type = %T, want *MissingCredentialError", err)
			}
			if missing.Name != tt.want {
				t.Fatalf("missing.Name = %q, want %q", missing.Name, tt.want)
			}
		})
	}
}

// TestSubmitRefusesWhenPresenterIDUnset is the explicit acceptance test for the
// fail-closed submit path.
func TestSubmitRefusesWhenPresenterIDUnset(t *testing.T) {
	creds := LoadCredentials(func(key string) string {
		switch key {
		case EnvAuthCode:
			return "COMPANYCODE"
		case EnvPresenterAuthCode:
			return "PRESENTERSECRET"
		default:
			return "" // CH_PRESENTER_ID is unset.
		}
	})
	err := creds.Validate()
	if err == nil {
		t.Fatal("Validate() accepted credentials with CH_PRESENTER_ID unset")
	}
	if !strings.Contains(err.Error(), "CH_PRESENTER_ID") {
		t.Fatalf("error %q does not name CH_PRESENTER_ID", err)
	}
}

func TestCredentialsLoadTrimsAndTreatsBlankAsMissing(t *testing.T) {
	creds := LoadCredentials(func(key string) string {
		switch key {
		case EnvAuthCode:
			return "  "
		case EnvPresenterID:
			return " presenter "
		case EnvPresenterAuthCode:
			return " auth "
		default:
			return ""
		}
	})
	if creds.CompanyAuthCode != "" {
		t.Errorf("CompanyAuthCode = %q, want empty", creds.CompanyAuthCode)
	}
	if creds.PresenterID != "presenter" {
		t.Errorf("PresenterID = %q", creds.PresenterID)
	}
	if creds.PresenterAuthCode != "auth" {
		t.Errorf("PresenterAuthCode = %q", creds.PresenterAuthCode)
	}
}

func TestCredentialsStringDoesNotRevealValues(t *testing.T) {
	creds := Credentials{CompanyAuthCode: "SECRET_C", PresenterID: "SECRET_P", PresenterAuthCode: "SECRET_A"}
	for _, got := range []string{creds.String(), creds.GoString()} {
		for _, secret := range []string{"SECRET_C", "SECRET_P", "SECRET_A"} {
			if strings.Contains(got, secret) {
				t.Errorf("credential representation %q leaked %q", got, secret)
			}
		}
	}
}
