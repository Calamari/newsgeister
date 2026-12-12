package feature_test

import (
	"testing"

	"go.laravel.com/laraveltest"

	"app/tests"
)

func TestTheComponentLibraryIsShownWhileDeveloping(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"APP_ENV": "local"}))

	client.Get("/dev/components").AssertOK().AssertInertia("Dev/Components")
	client.Get("/dev/mosaic").AssertOK().AssertInertia("Dev/Mosaic")
}

func TestTheComponentLibraryDoesNotExistOutsideLocal(t *testing.T) {
	tests.New(t).Get("/dev/components").AssertNotFound()
	tests.New(t).Get("/dev/mosaic").AssertNotFound()

	production := tests.New(t, laraveltest.Env(legalEnv), laraveltest.Env(map[string]string{"APP_ENV": "production", "APP_URL": "http://example.com",
		"QUEUE_CONNECTION": "database", "EMAIL_HMAC_KEY": "a-key-of-its-own-for-the-email-hmacs"}))
	production.Get("/dev/components").AssertNotFound()
	production.Get("/dev/mosaic").AssertNotFound()
}
