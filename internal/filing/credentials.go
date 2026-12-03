package filing

import (
	"fmt"
	"strings"
)

// Environment variable names holding credentials. These are the only credential
// sources the application reads, and their values are never logged, echoed in
// errors, or embedded in the review page.
const (
	EnvAuthCode          = "CH_AUTH_CODE"
	EnvPresenterID       = "CH_PRESENTER_ID"
	EnvPresenterAuthCode = "CH_PRESENTER_AUTH_CODE"
)

// Credentials holds the three Companies House credentials.
type Credentials struct {
	CompanyAuthCode   string
	PresenterID       string
	PresenterAuthCode string
}

// MissingCredentialError names exactly one absent environment variable.
type MissingCredentialError struct {
	Name string
}

func (e *MissingCredentialError) Error() string {
	return fmt.Sprintf("missing required environment variable %s", e.Name)
}

// LoadCredentials reads the three credentials from the supplied lookup
// function. Empty or whitespace-only values are treated as absent.
func LoadCredentials(getenv func(string) string) Credentials {
	return Credentials{
		CompanyAuthCode:   strings.TrimSpace(getenv(EnvAuthCode)),
		PresenterID:       strings.TrimSpace(getenv(EnvPresenterID)),
		PresenterAuthCode: strings.TrimSpace(getenv(EnvPresenterAuthCode)),
	}
}

// Validate fails closed on the first missing credential in a stable order, so
// the error names precisely which environment variable is missing.
func (c Credentials) Validate() error {
	switch {
	case c.CompanyAuthCode == "":
		return &MissingCredentialError{Name: EnvAuthCode}
	case c.PresenterID == "":
		return &MissingCredentialError{Name: EnvPresenterID}
	case c.PresenterAuthCode == "":
		return &MissingCredentialError{Name: EnvPresenterAuthCode}
	default:
		return nil
	}
}

// String and GoString keep accidental logging from revealing credentials.
func (c Credentials) String() string   { return "Credentials{redacted}" }
func (c Credentials) GoString() string { return "filing.Credentials{redacted}" }
