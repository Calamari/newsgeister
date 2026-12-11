package tests

import (
	"database/sql"
	"maps"
	"net/url"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/bootstrap"
)

var env = map[string]string{
	"APP_ENV":              "testing",
	"AI_FAKE":              "true",
	"APP_DEBUG":            "true",
	"BCRYPT_ROUNDS":        "4",
	"BROADCAST_CONNECTION": "discard",
	"CACHE_STORE":          "memory",
	"FEATURE_STORE":        "memory",
	"INERTIA_SSR":          "false",
	// Test feeds are served by httptest on 127.0.0.1, without delays.
	"INGEST_ALLOW_PRIVATE_NETWORKS": "true",
	// Scorers as without an Anthropic key: Laya active, no shadow. Tests
	// that need the LLM scorer or the shadow set a key and a share.
	"ANTHROPIC_API_KEY":             "",
	"NEWSGEISTER_ANTHROPIC_API_KEY": "",
	"SIGNALS_SCORER":                "auto",
	"SIGNALS_SHADOW_SCORER":         "auto",
	"SIGNALS_SHADOW_SHARE":          "0",
	"INGEST_HOST_DELAY":             "0s",
	// Simulations read the stories again each time, as tests add them.
	"STREAM_SIMULATION_TTL": "0s",
	"MAIL_MAILER":           "log",
	"OTEL_SDK_DISABLED":     "true",
	"QUEUE_CONNECTION":      "sync",
	// Raw HTML goes to a faked local disk, so tests need no S3.
	"RAW_HTML_DISK":  "local",
	"SEARCH_ENGINE":  "database",
	"SESSION_DRIVER": "memory",
	"SMS_SENDER":     "log",
	"WORKFLOW_STORE": "memory",
}

func New(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	with = append([]laraveltest.Option{
		laraveltest.Env(env),
		laraveltest.RefreshDatabase,
		laraveltest.FakeDisk("local"),
	}, with...)

	return laraveltest.New(t, bootstrap.Options(), with...)
}

// NewWith is New on options changed from bootstrap.Options, for a test
// that registers a service of its own (a mail transport that fails).
func NewWith(t testing.TB, change func(*laravel.Options), with ...laraveltest.Option) *laraveltest.Client {
	options := bootstrap.Options()
	change(&options)
	with = append([]laraveltest.Option{
		laraveltest.Env(env),
		laraveltest.RefreshDatabase,
		laraveltest.FakeDisk("local"),
	}, with...)

	return laraveltest.New(t, options, with...)
}

// NewCommitting is New without the test transaction, for tests of processes
// that run at the same time and must see each other's commits. It uses a
// database of its own beside the app's (created and migrated when needed)
// and empties the ingest tables first, so these tests can't run in parallel.
func NewCommitting(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()

	return NewCommittingWith(t, func(*laravel.Options) {}, with...)
}

// NewCommittingWith is NewCommitting on options changed from
// bootstrap.Options (a mail transport of the test's own).
func NewCommittingWith(t testing.TB, change func(*laravel.Options), with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()

	base := config.ReadTestingEnv(config.Root()).String("DATABASE_URL", "")
	u, err := url.Parse(base)
	if base == "" || err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		t.Skip("needs DATABASE_URL to point at PostgreSQL")
	}
	name := u.Path[1:] + "_committing"
	createDatabase(t, base, name)
	u.Path = "/" + name

	vars := maps.Clone(env)
	vars["DATABASE_URL"] = u.String()
	with = append([]laraveltest.Option{laraveltest.Env(vars), laraveltest.FakeDisk("local")}, with...)
	options := bootstrap.Options()
	change(&options)
	client := laraveltest.New(t, options, with...)

	client.Command("migrate --force").AssertSuccessful()
	_, err = db.Exec(client.Context(),
		"truncate sources, items, item_contents, host_turns, jobs restart identity cascade")
	if err != nil {
		t.Fatal(err)
	}

	return client
}

// NewOn is New on the database at databaseURL, migrated and without the
// test transaction, for benchmarks with data of their own.
func NewOn(t testing.TB, databaseURL string, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()

	return NewOnWith(t, databaseURL, func(*laravel.Options) {}, with...)
}

// NewOnWith is NewOn on options changed from bootstrap.Options (a mail
// transport of the benchmark's own).
func NewOnWith(t testing.TB, databaseURL string, change func(*laravel.Options), with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()
	options := bootstrap.Options()
	change(&options)
	vars := maps.Clone(env)
	vars["DATABASE_URL"] = databaseURL
	with = append([]laraveltest.Option{laraveltest.Env(vars), laraveltest.FakeDisk("local")}, with...)
	client := laraveltest.New(t, options, with...)
	client.Command("migrate --force").AssertSuccessful()

	return client
}

func createDatabase(t testing.TB, baseURL, name string) {
	t.Helper()

	conn, err := sql.Open("pgx", baseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	var exists bool
	if err := conn.QueryRow("select exists (select from pg_database where datname = $1)", name).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		if _, err := conn.Exec(`create database "` + name + `"`); err != nil {
			t.Fatal(err)
		}
	}
}
