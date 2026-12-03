package filing

import (
	"testing"
	"time"

	"github.com/kenny000666-apps/ch-filing-portal/config"
)

func baseFiling(t *testing.T) config.Filing {
	t.Helper()
	cfg, err := config.Default()
	if err != nil {
		t.Fatalf("config.Default(): %v", err)
	}
	return cfg.Filing
}

func baseRuntime() config.Runtime {
	return config.Runtime{
		GatewayURL:       "https://xmlgw.companieshouse.gov.uk/v1-0/xmlgw/Gateway",
		PackageReference: "9999",
		PresenterEmail:   "Ken@makemyidea.co.uk",
	}
}

func validSubmission(t *testing.T) config.Filing {
	t.Helper()
	f := baseFiling(t)
	f.StatementOfCapital.Shares[0].PrescribedParticulars = "Ordinary shares with full voting, dividend and capital rights."
	return f
}

func testNow() time.Time {
	return time.Date(2026, time.December, 3, 10, 0, 0, 0, time.UTC)
}
