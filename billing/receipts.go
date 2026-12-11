package billing

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/mail"

	"app/internal/billing"
	"app/internal/store"
	"app/services"
)

// mailQueue is the queue of account mail (accounts.MailQueue; this package
// can't import accounts, which imports it).
const mailQueue = "mail"

// ReceiptNumber writes a receipt's number with the install's prefix:
// "NG-000042".
func ReceiptNumber(ctx context.Context, number int64) string {
	return fmt.Sprintf("%s%06d", services.From(ctx).Billing.Business.ReceiptPrefix, number)
}

// The note on receipts under the small business rule (§ 19 UStG).
const (
	SmallBusinessNoteDE = "Gemäß § 19 UStG wird keine Umsatzsteuer berechnet."
	SmallBusinessNoteEN = "No VAT is charged under the small business rule, § 19 UStG."
)

// ReceiptMail is the receipt the app sends for each paid period, in
// German and English. Under the small business rule (the default tax mode)
// it shows no VAT and carries the § 19 UStG note; in the vat mode it shows
// the VAT in the gross amount. The legal wording is a placeholder until
// the tax adviser confirms it (docs/how-to/billing.md).
type ReceiptMail struct {
	Number            string
	Date              time.Time
	BusinessName      string
	BusinessAddress   string
	BusinessTaxNumber string
	BusinessVATID     string
	BusinessEmail     string
	SmallBusiness     bool
	Gross             string
	Net               string
	Tax               string
	Rate              string
	Country           string
	PeriodStart       time.Time
	PeriodEnd         time.Time
	Yearly            bool
}

func (m ReceiptMail) Build() mail.Message {
	planDE, planEN := "NewsGeister Bezahl-Plan, monatlich", "NewsGeister paid plan, monthly"
	if m.Yearly {
		planDE, planEN = "NewsGeister Bezahl-Plan, jährlich", "NewsGeister paid plan, yearly"
	}
	seller := m.BusinessName + "\n" + m.BusinessAddress
	if m.BusinessTaxNumber != "" {
		seller += "\nSteuernummer / tax number: " + m.BusinessTaxNumber
	}
	if m.BusinessVATID != "" {
		seller += "\nUSt-IdNr. / VAT ID: " + m.BusinessVATID
	}
	if m.BusinessEmail != "" {
		seller += "\n" + m.BusinessEmail
	}
	taxDE := fmt.Sprintf("Betrag: %s\n%s", m.Gross, SmallBusinessNoteDE)
	taxEN := fmt.Sprintf("Amount: %s\n%s", m.Gross, SmallBusinessNoteEN)
	if !m.SmallBusiness {
		taxDE = fmt.Sprintf("Betrag (brutto): %s\ndarin enthaltene Umsatzsteuer %s (%s): %s\nNettobetrag: %s", m.Gross, m.Rate, m.Country, m.Tax, m.Net)
		taxEN = fmt.Sprintf("Amount (gross): %s\nincluding VAT %s (%s): %s\nNet amount: %s", m.Gross, m.Rate, m.Country, m.Tax, m.Net)
	}
	var b strings.Builder
	fmt.Fprintf(&b, `Quittung %[1]s
(English below)

Vielen Dank für deine Zahlung.

%[2]s

Quittungsnummer: %[1]s
Datum: %[3]s
Leistung: %[4]s, %[5]s bis %[6]s
%[7]s

[Platzhalter: Die rechtlichen Angaben dieser Quittung werden vor dem Start von der Steuerberatung geprüft.]

--

Receipt %[1]s

Thank you for your payment.

%[2]s

Receipt number: %[1]s
Date: %[10]s
Service: %[8]s, %[11]s to %[12]s
%[9]s

[Placeholder: the legal wording of this receipt is checked by the tax adviser before launch.]
`, m.Number, seller, DateDE(m.Date), planDE, DateDE(m.PeriodStart), DateDE(m.PeriodEnd), taxDE, planEN, taxEN,
		Date(m.Date), Date(m.PeriodStart), Date(m.PeriodEnd))

	return mail.Message{Subject: "NewsGeister: Quittung / receipt " + m.Number, Text: b.String()}
}

// ReceiptMailOf fills a receipt's mail.
func ReceiptMailOf(ctx context.Context, r store.Receipt) ReceiptMail {
	business := services.From(ctx).Billing.Business

	return ReceiptMail{
		Number: ReceiptNumber(ctx, r.Number), Date: r.PaidAt,
		BusinessName: business.Name, BusinessAddress: business.Address, BusinessTaxNumber: business.TaxNumber,
		BusinessVATID: business.VATID, BusinessEmail: business.Email, SmallBusiness: r.TaxMode == billing.TaxSmallBusiness,
		Gross: r.Amount.String(), Net: r.Net.String(), Tax: r.Tax.String(), Rate: billing.FormatRate(r.RateBasisPoints),
		Country: r.Country, PeriodStart: r.PeriodStart, PeriodEnd: r.PeriodEnd,
		Yearly: r.Interval == string(billing.Yearly),
	}
}

// sendReceipts queues the mail of receipts and records that it was
// queued. The receipt is written with its mail not queued
// (mail_queued_at), in the sync's transaction; the mail is queued after
// the commit (Laravel Go queues after it, on the queue's own connection).
// If the process stops in between, the hourly check queues it: no receipt
// mail is lost (one may go out twice, if the record fails after the mail
// was queued).
func sendReceipts(ctx context.Context, receipts []store.Receipt) error {
	var errs []error
	st := services.From(ctx).Store
	for _, r := range receipts {
		if err := mail.To(mail.Addr(r.Email)).OnQueue(mailQueue).Queue(ctx, ReceiptMailOf(ctx, r)); err != nil {
			errs = append(errs, fmt.Errorf("billing: queueing receipt %d: %w", r.Number, err))
			continue
		}
		if err := st.NoteReceiptMailed(ctx, r.Number); err != nil {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

// Date writes a day the way the app's messages do: "12 January 2027", in
// UTC like the rest of the app's dates on the server.
func Date(t time.Time) string {
	return t.UTC().Format("2 January 2006")
}

// DateDE writes a day for the German part of a receipt: "12.01.2027".
func DateDE(t time.Time) string {
	return t.UTC().Format("02.01.2006")
}
