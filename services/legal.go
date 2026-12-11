package services

import (
	"errors"
	"net/mail"
	"strings"

	"go.laravel.com/config"
)

// Legal is the operator's data for the legal pages and the emails'
// footers (LEGAL_*). Nothing here is ever made up: what config doesn't
// set is a visible placeholder outside production, and production refuses
// to start without the required values (CheckLegal).
type Legal struct {
	// Required in production.
	Name    string
	Address string
	Email   string
	// Optional.
	Phone string
	VATID string
	// Form is the legal form (GmbH, UG, e. K., ...), Representative the
	// people authorised to represent a company, Register the register
	// court and number: § 5 (1) nos. 1 and 4 DDG for a company.
	Form           string
	Representative string
	Register       string
	// EditorialResponsible is the person responsible for the editorial
	// content (§ 18 (2) MStV): the operator when unset.
	EditorialResponsible string
	// EditorialAddress is that person's address: the operator's when unset.
	EditorialAddress string
	// SupervisoryAuthority is the data protection authority of the
	// operator's federal state.
	SupervisoryAuthority string
	// HostingProvider and MailProvider name the processors that host the
	// app and send its email.
	HostingProvider string
	MailProvider    string
}

// LegalRequired are the LEGAL_* variables production can't start without.
var LegalRequired = []string{"LEGAL_NAME", "LEGAL_ADDRESS", "LEGAL_EMAIL"}

// legalValue is a LEGAL_* value as the pages use it: a line break is
// written as \n in the env file, every line is trimmed, and empty lines are
// dropped, so a value of only spaces or a literal \n counts as unset.
func legalValue(env *config.Env, name string) string {
	var lines []string
	for line := range strings.SplitSeq(strings.ReplaceAll(env.String(name, ""), `\n`, "\n"), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}

	return strings.Join(lines, "\n")
}

func newLegal(env *config.Env) Legal {
	value := func(name string) string { return legalValue(env, name) }

	return Legal{
		Name:                 value("LEGAL_NAME"),
		Address:              value("LEGAL_ADDRESS"),
		Email:                value("LEGAL_EMAIL"),
		Phone:                value("LEGAL_PHONE"),
		VATID:                value("LEGAL_VAT_ID"),
		Form:                 value("LEGAL_FORM"),
		Representative:       value("LEGAL_REPRESENTATIVE"),
		Register:             value("LEGAL_REGISTER"),
		EditorialResponsible: value("LEGAL_EDITORIAL_RESPONSIBLE"),
		EditorialAddress:     value("LEGAL_EDITORIAL_ADDRESS"),
		SupervisoryAuthority: value("LEGAL_SUPERVISORY_AUTHORITY"),
		HostingProvider:      value("LEGAL_HOSTING_PROVIDER"),
		MailProvider:         value("LEGAL_MAIL_PROVIDER"),
	}
}

// CheckLegal refuses to start production without the operator's name,
// address and email: the Impressum (§ 5 DDG) can't be published without
// them, and the app must never stand in values of its own. A value that is
// empty once trimmed counts as missing, and LEGAL_EMAIL must be one plain
// address, in every environment.
func CheckLegal(env *config.Env, app config.App) error {
	var errs []error
	if email := legalValue(env, "LEGAL_EMAIL"); email != "" && !plainAddress(email) {
		errs = append(errs, errors.New("config: LEGAL_EMAIL isn't an email address: give one address, such as legal@example.org"))
	}
	if app.Env != config.Production {
		return errors.Join(errs...)
	}
	var missing []string
	for _, name := range LegalRequired {
		if legalValue(env, name) == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		errs = append(errs, errors.New("config: "+strings.Join(missing, ", ")+
			" must be set in production: the Impressum and the privacy policy name the operator (docs/how-to/legal.md)"))
	}

	return errors.Join(errs...)
}

// plainAddress reports whether s is one bare address (no name, no angle
// brackets, no second address).
func plainAddress(s string) bool {
	a, err := mail.ParseAddress(s)

	return err == nil && a.Name == "" && a.Address == s
}
