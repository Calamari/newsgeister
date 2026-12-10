package feature_test

import (
	"testing"

	"app/tests"
)

func TestTheLandingPageRendersForGuests(t *testing.T) {
	client := tests.New(t)

	client.Get("/").AssertOK().AssertInertia("Welcome").AssertProp("auth.user", nil)
}
