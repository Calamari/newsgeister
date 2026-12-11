package billing

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/stripe/stripe-go/v87/webhook"
)

// The events the app subscribes to. Each one only says "this customer's
// subscriptions changed": the app then reads them from Stripe, so an event
// that arrives late or twice can't put an older state back.
var Events = []string{
	"checkout.session.completed",
	"customer.subscription.created",
	"customer.subscription.updated",
	"customer.subscription.deleted",
	"invoice.paid",
	"invoice.payment_failed",
}

// SignatureTolerance is how old a signature may be: Stripe's default, which
// keeps a captured request from being replayed later.
const SignatureTolerance = webhook.DefaultTolerance

// ErrSignature is returned for an event whose signature is missing, wrong
// or too old.
var ErrSignature = errors.New("billing: the webhook signature is missing, invalid or too old")

// Event is what the app reads of a verified webhook event.
type Event struct {
	ID   string
	Type string
	// CustomerID is the customer of the event's object (a Checkout session,
	// subscription or invoice).
	CustomerID string
	// ClientReferenceID is the person's id a Checkout session was started
	// for; empty for other events.
	ClientReferenceID string
}

// Handled reports whether the app acts on the event's type.
func (e Event) Handled() bool {
	return slices.Contains(Events, e.Type)
}

// UserID is the person a Checkout session was started for, from
// ClientReferenceID.
func (e Event) UserID() (int64, bool) {
	id, err := strconv.ParseInt(e.ClientReferenceID, 10, 64)

	return id, err == nil && id > 0
}

// ParseEvent verifies the Stripe-Signature header of a webhook request
// against the endpoint's signing secret and reads the event. Only the
// event's id, type and the customer of its object are read, so the
// endpoint's API version doesn't matter.
func ParseEvent(payload []byte, signature, secret string) (Event, error) {
	if secret == "" {
		return Event{}, errors.New("billing: no webhook secret")
	}
	if err := webhook.ValidatePayloadWithTolerance(payload, signature, secret, SignatureTolerance); err != nil {
		return Event{}, fmt.Errorf("%w: %w", ErrSignature, err)
	}
	var raw struct {
		ID     string `json:"id"`
		Object string `json:"object"`
		Type   string `json:"type"`
		Data   struct {
			Object struct {
				Customer          json.RawMessage `json:"customer"`
				ClientReferenceID string          `json:"client_reference_id"`
			} `json:"object"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &raw); err != nil {
		return Event{}, fmt.Errorf("billing: reading the event: %w", err)
	}
	if raw.Object != "event" || raw.ID == "" || raw.Type == "" {
		return Event{}, errors.New("billing: the payload is not an event")
	}

	return Event{
		ID:                raw.ID,
		Type:              raw.Type,
		CustomerID:        objectID(raw.Data.Object.Customer),
		ClientReferenceID: raw.Data.Object.ClientReferenceID,
	}, nil
}

// objectID reads a field that is an id or an expanded object with one.
func objectID(field json.RawMessage) string {
	var id string
	if json.Unmarshal(field, &id) == nil {
		return id
	}
	var object struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(field, &object)

	return object.ID
}

// Sign returns the Stripe-Signature header of payload as Stripe would send
// it at t, for tests and the local fake.
func Sign(payload []byte, secret string, t time.Time) string {
	sig := webhook.ComputeSignature(t, payload, secret)

	return fmt.Sprintf("t=%d,v1=%x", t.Unix(), sig)
}
