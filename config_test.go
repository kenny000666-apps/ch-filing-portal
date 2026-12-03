package main

import (
	"strings"
	"testing"
)

func TestLoadCredentialsFailsClosed(t *testing.T) {
	cfg := loadTestConfig(t)

	set := func(t *testing.T, company, auth, presenter, presenterAuth, pkg string) {
		t.Helper()
		t.Setenv("CH_COMPANY_NUMBER", company)
		t.Setenv("CH_AUTH_CODE", auth)
		t.Setenv("CH_PRESENTER_ID", presenter)
		t.Setenv("CH_PRESENTER_AUTH_CODE", presenterAuth)
		t.Setenv("CH_PACKAGE_REFERENCE", pkg)
	}

	t.Run("missing company number", func(t *testing.T) {
		set(t, "", "AbCdEf", "", "", "")
		_, err := cfg.loadCredentials()
		if err == nil || !strings.Contains(err.Error(), "CH_COMPANY_NUMBER") {
			t.Fatalf("expected CH_COMPANY_NUMBER error, got %v", err)
		}
	})

	t.Run("missing auth code", func(t *testing.T) {
		set(t, "15325837", "", "", "", "")
		_, err := cfg.loadCredentials()
		if err == nil || !strings.Contains(err.Error(), "CH_AUTH_CODE") {
			t.Fatalf("expected CH_AUTH_CODE error, got %v", err)
		}
	})

	t.Run("company number mismatch", func(t *testing.T) {
		set(t, "99999999", "AbCdEf", "", "", "")
		_, err := cfg.loadCredentials()
		if err == nil || !strings.Contains(err.Error(), "does not match") {
			t.Fatalf("expected mismatch error, got %v", err)
		}
	})

	t.Run("short auth code", func(t *testing.T) {
		set(t, "15325837", "ABC", "", "", "")
		_, err := cfg.loadCredentials()
		if err == nil || !strings.Contains(err.Error(), "6-8") {
			t.Fatalf("expected auth-code length error, got %v", err)
		}
	})

	t.Run("presenter credentials are optional at startup", func(t *testing.T) {
		set(t, "15325837", "AbCdEf", "", "", "")
		creds, err := cfg.loadCredentials()
		if err != nil {
			t.Fatalf("presenter credentials must be optional at startup: %v", err)
		}
		if creds.PresenterID != "" || creds.PresenterAuthCode != "" {
			t.Fatalf("unexpected presenter credentials: %+v", creds)
		}
		if len(creds.missingForSubmit(cfg)) != 3 {
			t.Fatalf("expected presenter ID, presenter auth code and package reference to be missing, got %+v", creds.missingForSubmit(cfg))
		}
	})

	t.Run("package reference can come from config", func(t *testing.T) {
		set(t, "15325837", "AbCdEf", "900000000001", "presenter-secret", "")
		cfg2 := cfg
		cfg2.Gateway.PackageReference = "0012"
		creds, err := cfg2.loadCredentials()
		if err != nil {
			t.Fatal(err)
		}
		if creds.PackageReference != "0012" {
			t.Fatalf("expected config package reference fallback, got %q", creds.PackageReference)
		}
	})
}

func TestMissingCredentialDescriptions(t *testing.T) {
	creds := Credentials{}
	missing := creds.missingForSubmit(Config{})
	names := map[string]bool{}
	for _, m := range missing {
		if m.Name == "" || m.Env == "" || m.Description == "" {
			t.Fatalf("incomplete missing-credential entry: %+v", m)
		}
		names[m.Env] = true
	}
	for _, want := range []string{"CH_COMPANY_NUMBER", "CH_AUTH_CODE", "CH_PRESENTER_ID", "CH_PRESENTER_AUTH_CODE", "CH_PACKAGE_REFERENCE"} {
		if !names[want] {
			t.Fatalf("missing-credential list does not name %s: %+v", want, missing)
		}
	}
}
