package filing

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kenny000666-apps/ch-filing-portal/config"
)

var (
	companyNumberRE = regexp.MustCompile(`^[0-9]{6,8}$`)
	sicCodeRE       = regexp.MustCompile(`^[0-9]{4,5}$`)
	currencyRE      = regexp.MustCompile(`^[A-Z]{3}$`)
	decimalRE       = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,6})?$`)
	emailRE         = regexp.MustCompile(`^[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}$`)
)

// Validate checks the editable filing payload against the published CS01
// constraints that can be checked locally. It allows template placeholders so
// that a preview can still be rendered before every value is known.
//
// It does not contact Companies House and does not inspect credentials.
func Validate(f config.Filing, now time.Time) error {
	name := strings.TrimSpace(f.Company.Name)
	if n := utf8.RuneCountInString(name); n < 3 || n > 160 {
		return fmt.Errorf("company.name must be between 3 and 160 characters")
	}
	if !companyNumberRE.MatchString(strings.TrimSpace(f.Company.Number)) {
		return fmt.Errorf("company.number must be 6 to 8 digits")
	}
	date, err := time.Parse("2006-01-02", strings.TrimSpace(f.Company.ConfirmationDate))
	if err != nil {
		return fmt.Errorf("company.confirmationDate must be a date in YYYY-MM-DD form")
	}
	today := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	if date.After(today) {
		return fmt.Errorf("company.confirmationDate must not be in the future (CS01 ReviewDate rule)")
	}
	if email := strings.TrimSpace(f.Company.RegisteredEmail); email == "" || len(email) > 256 || !emailRE.MatchString(email) {
		return fmt.Errorf("company.registeredEmail must be a valid email address")
	}

	if len(f.Company.SICCodes) == 0 {
		return fmt.Errorf("company.sicCodes must contain at least one SIC code")
	}
	if len(f.Company.SICCodes) > 4 {
		return fmt.Errorf("company.sicCodes must contain at most 4 SIC codes (published CS01 limit)")
	}
	for i, code := range f.Company.SICCodes {
		if !sicCodeRE.MatchString(strings.TrimSpace(code)) {
			return fmt.Errorf("company.sicCodes[%d] must be 4 or 5 digits", i)
		}
	}

	soc := f.StatementOfCapital
	if !currencyRE.MatchString(strings.TrimSpace(soc.Currency)) {
		return fmt.Errorf("statementOfCapital.currency must be a 3-letter ISO currency code")
	}
	if err := validateDecimal("statementOfCapital.totalAmountUnpaid", soc.TotalAmountUnpaid, false); err != nil {
		return err
	}
	if err := validateDecimal("statementOfCapital.totalNumberOfIssuedShares", soc.TotalNumberOfIssuedShares, true); err != nil {
		return err
	}
	if err := validateDecimal("statementOfCapital.totalAggregateNominalValue", soc.TotalAggregateNominalValue, true); err != nil {
		return err
	}
	if len(soc.Shares) == 0 {
		return fmt.Errorf("statementOfCapital.shares must contain at least one share class")
	}
	classes := make(map[string]bool, len(soc.Shares))
	for i, s := range soc.Shares {
		prefix := fmt.Sprintf("statementOfCapital.shares[%d]", i)
		class := strings.TrimSpace(s.ShareClass)
		if class == "" {
			return fmt.Errorf("%s.shareClass must not be empty", prefix)
		}
		if utf8.RuneCountInString(class) > 50 {
			return fmt.Errorf("%s.shareClass must be at most 50 characters (published CS01 limit)", prefix)
		}
		classes[class] = true
		if strings.TrimSpace(s.PrescribedParticulars) == "" {
			return fmt.Errorf("%s.prescribedParticulars must not be empty (required by the CS01 schema)", prefix)
		}
		if utf8.RuneCountInString(s.PrescribedParticulars) > 4000 {
			return fmt.Errorf("%s.prescribedParticulars must be at most 4000 characters (published CS01 limit)", prefix)
		}
		if err := validateDecimal(prefix+".numShares", s.NumShares, true); err != nil {
			return err
		}
		if err := validateDecimal(prefix+".aggregateNominalValue", s.AggregateNominalValue, true); err != nil {
			return err
		}
	}

	if len(f.Shareholders) == 0 {
		return fmt.Errorf("shareholders must contain at least one shareholder")
	}
	for i, sh := range f.Shareholders {
		prefix := fmt.Sprintf("shareholders[%d]", i)
		if !classes[strings.TrimSpace(sh.ShareClass)] {
			return fmt.Errorf("%s.shareClass must match a share class in statementOfCapital.shares", prefix)
		}
		if err := validateDecimal(prefix+".numberHeld", sh.NumberHeld, false); err != nil {
			return err
		}
		surname := strings.TrimSpace(sh.Name.Surname)
		if surname == "" {
			return fmt.Errorf("%s.name.surname must not be empty", prefix)
		}
		if utf8.RuneCountInString(surname) > 160 {
			return fmt.Errorf("%s.name.surname must be at most 160 characters (published CS01 limit)", prefix)
		}
		if utf8.RuneCountInString(strings.TrimSpace(sh.Name.Forename)) > 50 {
			return fmt.Errorf("%s.name.forename must be at most 50 characters (published CS01 limit)", prefix)
		}
	}
	return nil
}

func validateDecimal(path, s string, positive bool) error {
	s = strings.TrimSpace(s)
	if !decimalRE.MatchString(s) {
		return fmt.Errorf("%s must be a non-negative decimal number", path)
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return fmt.Errorf("%s must be a non-negative decimal number", path)
	}
	if positive && r.Sign() <= 0 {
		return fmt.Errorf("%s must be greater than zero", path)
	}
	return nil
}

// ValidateForSubmission applies the stricter checks that must pass before
// anything is transmitted: required declarations must be true and no submitted
// field may still contain a template placeholder.
func ValidateForSubmission(f config.Filing, now time.Time) error {
	if err := Validate(f, now); err != nil {
		return err
	}
	if !f.Declarations.StateConfirmation {
		return fmt.Errorf("declarations.stateConfirmation must be true (CS01 schema allows only true)")
	}
	if !f.Declarations.AcceptLawfulPurposeStatement {
		return fmt.Errorf("declarations.acceptLawfulPurposeStatement must be true (CS01 schema allows only true)")
	}
	if p := PayloadPlaceholders(f); len(p) > 0 {
		return fmt.Errorf("filing field %s still contains a template placeholder; edit the filing data before submitting", p[0])
	}
	return nil
}

// PayloadPlaceholders returns the paths of submitted fields that still contain
// a __PLACEHOLDER__ value. Review-only data (registered office, PSC, directors)
// is deliberately excluded because none of it is sent in a CS01.
func PayloadPlaceholders(f config.Filing) []string {
	var out []string
	add := func(path, value string) {
		if config.IsPlaceholder(value) {
			out = append(out, path)
		}
	}
	add("company.name", f.Company.Name)
	add("company.number", f.Company.Number)
	add("company.confirmationDate", f.Company.ConfirmationDate)
	add("company.registeredEmail", f.Company.RegisteredEmail)
	for i, code := range f.Company.SICCodes {
		add(fmt.Sprintf("company.sicCodes[%d]", i), code)
	}
	soc := f.StatementOfCapital
	add("statementOfCapital.currency", soc.Currency)
	add("statementOfCapital.totalAmountUnpaid", soc.TotalAmountUnpaid)
	add("statementOfCapital.totalNumberOfIssuedShares", soc.TotalNumberOfIssuedShares)
	add("statementOfCapital.totalAggregateNominalValue", soc.TotalAggregateNominalValue)
	for i, s := range soc.Shares {
		prefix := fmt.Sprintf("statementOfCapital.shares[%d]", i)
		add(prefix+".shareClass", s.ShareClass)
		add(prefix+".prescribedParticulars", s.PrescribedParticulars)
		add(prefix+".numShares", s.NumShares)
		add(prefix+".aggregateNominalValue", s.AggregateNominalValue)
	}
	for i, sh := range f.Shareholders {
		prefix := fmt.Sprintf("shareholders[%d]", i)
		add(prefix+".shareClass", sh.ShareClass)
		add(prefix+".numberHeld", sh.NumberHeld)
		add(prefix+".name.surname", sh.Name.Surname)
		add(prefix+".name.forename", sh.Name.Forename)
	}
	return out
}
