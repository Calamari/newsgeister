package services

import (
	"errors"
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
	// EditorialResponsible is the person responsible for the editorial
	// content (§ 18 (2) MStV): the operator when unset.
	EditorialResponsible string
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

func newLegal(env *config.Env) Legal {
	value := func(name string) string {
		// A line break in the address is written as \n in the env file.
		return strings.TrimSpace(strings.ReplaceAll(env.String(name, ""), `\n`, "\n"))
	}

	return Legal{
		Name:                 value("LEGAL_NAME"),
		Address:              value("LEGAL_ADDRESS"),
		Email:                value("LEGAL_EMAIL"),
		Phone:                value("LEGAL_PHONE"),
		VATID:                value("LEGAL_VAT_ID"),
		EditorialResponsible: value("LEGAL_EDITORIAL_RESPONSIBLE"),
		SupervisoryAuthority: value("LEGAL_SUPERVISORY_AUTHORITY"),
		HostingProvider:      value("LEGAL_HOSTING_PROVIDER"),
		MailProvider:         value("LEGAL_MAIL_PROVIDER"),
	}
}

// CheckLegal refuses to start production without the operator's name,
// address and email: the Impressum (§ 5 DDG) can't be published without
// them, and the app must never stand in values of its own.
func CheckLegal(env *config.Env, app config.App) error {
	if app.Env != config.Production {
		return nil
	}
	var missing []string
	for _, name := range LegalRequired {
		if strings.TrimSpace(env.String(name, "")) == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return errors.New("config: " + strings.Join(missing, ", ") +
			" must be set in production: the Impressum and the privacy policy name the operator (docs/how-to/legal.md)")
	}

	return nil
}
