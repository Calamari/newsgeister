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

// ReceiptMail is the receipt the app sends for each paid period, in
// German and English. The legal wording is a placeholder until the tax
// adviser and phase 8's legal texts confirm it (docs/how-to/billing.md).
type ReceiptMail struct {
	Number          string
	Date            string
	BusinessName    string
	BusinessAddress string
	BusinessVATID   string
	BusinessEmail   string
	Gross           string
	Net             string
	Tax             string
	Rate            string
	Country         string
	PeriodStart     string
	PeriodEnd       string
	Yearly          bool
}

func (m ReceiptMail) Build() mail.Message {
	var b strings.Builder
	planDE, planEN := "NewsGeister Bezahl-Plan, monatlich", "NewsGeister paid plan, monthly"
	if m.Yearly {
		planDE, planEN = "NewsGeister Bezahl-Plan, jährlich", "NewsGeister paid plan, yearly"
	}
	seller := m.BusinessName + "\n" + m.BusinessAddress
	if m.BusinessVATID != "" {
		seller += "\nUSt-IdNr. / VAT ID: " + m.BusinessVATID
	}
	if m.BusinessEmail != "" {
		seller += "\n" + m.BusinessEmail
	}
	fmt.Fprintf(&b, `Quittung %[1]s
(English below)

Vielen Dank für deine Zahlung.

%[2]s

Quittungsnummer: %[1]s
Datum: %[3]s
Leistung: %[4]s, %[5]s bis %[6]s
Betrag (brutto): %[7]s
darin enthaltene Umsatzsteuer %[8]s (%[9]s): %[10]s
Nettobetrag: %[11]s

[Platzhalter: Die rechtlichen Angaben dieser Quittung werden vor dem Start von der Steuerberatung geprüft.]

--

Receipt %[1]s

Thank you for your payment.

%[2]s

Receipt number: %[1]s
Date: %[3]s
Service: %[12]s, %[5]s to %[6]s
Amount (gross): %[7]s
including VAT %[8]s (%[9]s): %[10]s
Net amount: %[11]s

[Placeholder: the legal wording of this receipt is checked by the tax adviser before launch.]
`, m.Number, seller, m.Date, planDE, m.PeriodStart, m.PeriodEnd, m.Gross, m.Rate, m.Country, m.Tax, m.Net, planEN)

	return mail.Message{Subject: "NewsGeister: Quittung / receipt " + m.Number, Text: b.String()}
}

// ReceiptMailOf fills a receipt's mail.
func ReceiptMailOf(ctx context.Context, r store.Receipt) ReceiptMail {
	business := services.From(ctx).Billing.Business

	return ReceiptMail{
		Number: ReceiptNumber(ctx, r.Number), Date: Date(r.PaidAt),
		BusinessName: business.Name, BusinessAddress: business.Address, BusinessVATID: business.VATID, BusinessEmail: business.Email,
		Gross: r.Amount.String(), Net: r.Net.String(), Tax: r.Tax.String(), Rate: billing.FormatRate(r.RateBasisPoints),
		Country: r.Country, PeriodStart: Date(r.PeriodStart), PeriodEnd: Date(r.PeriodEnd),
		Yearly: r.Interval == string(billing.Yearly),
	}
}

// sendReceipts queues the mail of receipts just written.
func sendReceipts(ctx context.Context, receipts []store.Receipt) error {
	var errs []error
	for _, r := range receipts {
		if err := mail.To(mail.Addr(r.Email)).OnQueue(mailQueue).Queue(ctx, ReceiptMailOf(ctx, r)); err != nil {
			errs = append(errs, fmt.Errorf("billing: queueing receipt %d: %w", r.Number, err))
		}
	}

	return errors.Join(errs...)
}

// Date writes a day the way the app's messages do: "12 January 2027", in
// UTC like the rest of the app's dates on the server.
func Date(t time.Time) string {
	return t.UTC().Format("2 January 2006")
}
