package tests

import (
	"testing"

	"go.laravel.com/laraveltest"

	"app/bootstrap"
)

func New(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	with = append([]laraveltest.Option{
		laraveltest.Env(map[string]string{
			"ADMIN_PASSWORD":       "",
			"ADMIN_USER":           "",
			"APP_ENV":              "testing",
			"APP_DEBUG":            "true",
			"BCRYPT_ROUNDS":        "4",
			"BROADCAST_CONNECTION": "discard",
			"CACHE_STORE":          "memory",
			"FEATURE_STORE":        "memory",
			"INERTIA_SSR":          "false",
			// Test feeds are served by httptest on 127.0.0.1, without delays.
			"INGEST_ALLOW_PRIVATE_NETWORKS": "true",
			"INGEST_HOST_DELAY":             "0s",
			"MAIL_MAILER":                   "log",
			"OTEL_SDK_DISABLED":             "true",
			"QUEUE_CONNECTION":              "sync",
			// Raw HTML goes to a faked local disk, so tests need no S3.
			"RAW_HTML_DISK":  "local",
			"SEARCH_ENGINE":  "database",
			"SESSION_DRIVER": "memory",
			"SMS_SENDER":     "log",
			"WORKFLOW_STORE": "memory",
		}),
		laraveltest.RefreshDatabase,
		laraveltest.FakeDisk("local"),
	}, with...)

	return laraveltest.New(t, bootstrap.Options(), with...)
}
