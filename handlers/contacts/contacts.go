// Package contacts is the contact form (/contact), linked from the
// Impressum: anyone, signed in or out, can write to the operator. The
// message goes by email to LEGAL_EMAIL, with the sender's address as
// Reply-To; the sender gets no copy (a form that mails any address it is
// given would send spam for others), and the app keeps nothing of it once
// the email is sent.
package contacts

import (
	"errors"
	"fmt"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/mail"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/domain"
	"app/legal"
	"app/models"
	"app/notices"
	"app/services"
)

// MessageLength is the most characters a message may have.
const MessageLength = 5000

// MailQueue is the queue of the email to the operator: account mail.
const MailQueue = "mail"

// Show shows the form.
func Show(r *web.Request) *web.Response {
	return inertia.Render("Contact/Show", inertia.Props{
		"signedIn":  models.CurrentUser(r) != nil,
		"available": services.From(r).Legal.Email != "",
	})
}

type Contact struct {
	Name    string `json:"name"`
	Email   string `json:"email" transform:"lowercase"`
	Message string `json:"message"`
}

func (f *Contact) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Max(200)),
		rule.Field(&f.Email, rule.When(f.Email != "", rule.Email), rule.Max(255)),
		rule.Field(&f.Message, rule.Required, rule.Min(10), rule.Max(MessageLength)),
	)
}

// Store sends the message to the operator. A signed-in person's replies
// go to their account's address; a guest gives one.
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Contact]()
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	replyTo := domain.NormalizeEmail(form.Email)
	key := "contact:ip:" + r.IP()
	if user != nil {
		replyTo = user.Email
		key = fmt.Sprintf("contact:user:%d", user.ID)
	} else if replyTo == "" {
		return web.Invalid("email", "Give your email address, so we can answer.")
	}
	to := services.From(r).Legal.Email
	if to == "" {
		// Only locally: production doesn't start without LEGAL_EMAIL.
		return web.Invalid("message", "The contact form isn't set up: LEGAL_EMAIL is not set.")
	}

	_, err = rate.Attempt(r, key, rate.PerMinute(3), rate.PerDay(10))
	if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
		return web.Fail(tooMany.On("message", "You sent a lot of messages. Try again in :seconds seconds."))
	} else if err != nil {
		return web.Fail(err)
	}

	name, _ := domain.CleanUserText(form.Name, 200)
	text, _ := domain.CleanUserText(form.Message, MessageLength)
	lang := legal.Lang(r)
	m := Message{Name: name, ReplyTo: replyTo, Text: text, Language: lang, SignedIn: user != nil, At: date.Now(r).UTC().Format("2006-01-02 15:04 MST")}
	if err := mail.To(mail.Addr(to)).OnQueue(MailQueue).Queue(r, m); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", legal.Pick(r, "Thanks. Your message is on its way to us; we answer by email.",
		"Danke. Deine Nachricht ist unterwegs zu uns; wir antworten per E-Mail."))

	return web.Redirect("/contact")
}

// Message is the email to the operator, in English (the operator's
// language of the admin area), naming the language the sender wrote in.
type Message struct {
	Name, ReplyTo, Text, Language, At string
	SignedIn                          bool
}

func (m Message) Build() mail.Message {
	from := m.Name
	if from == "" {
		from = "(no name given)"
	}
	account := "a guest"
	if m.SignedIn {
		account = "a signed-in account (the address is the account's)"
	}
	msg := notices.Email{
		Language: "en",
		Subject:  "Message from the contact form",
		Heading:  "Message from the contact form",
		Lines: []string{
			"From: " + from + " <" + m.ReplyTo + ">, " + account + ". Answer this email to reply.",
			"Language: " + m.Language + ". Sent: " + m.At + ".",
			m.Text,
		},
	}.Build()
	msg.ReplyTo = []mail.Address{mail.Addr(m.ReplyTo)}

	return msg
}
