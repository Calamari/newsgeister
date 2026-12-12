package feature_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	osexec "os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/getsentry/sentry-go"
	"github.com/joho/godotenv"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"

	"app/admin"
	"app/bootstrap"
	"app/database/factories"
	"app/doctor"
	"app/handlers/readiness"
	"app/internal/redact"
	"app/internal/store"
	"app/metrics"
	"app/monitoring"
	"app/services"
	"app/tests"
)

func TestUpAndReadyAnswerOnceTheDatabaseIsMigrated(t *testing.T) {
	client := tests.New(t)
	if body := client.Get("/up").AssertOK().AssertHeader("Content-Type", "text/plain; charset=utf-8").Body; body != "OK" {
		t.Errorf("/up says %q", body)
	}
	client.Travel(time.Minute)
	client.Get("/ready").AssertOK().AssertSee("Ready.").AssertHeader("Cache-Control", "no-store")

	// A migration the binary knows that hasn't run: not ready, once the
	// answer kept for two seconds is old.
	if _, err := db.Exec(client.Context(), `delete from migrations where migration = (select max(migration) from migrations)`); err != nil {
		t.Fatal(err)
	}
	client.Get("/ready").AssertOK()
	client.Travel(readiness.CacheFor)
	client.Get("/ready").AssertStatus(http.StatusServiceUnavailable).AssertDontSee("migration")
	client.Travel(time.Minute)
}

// runDoctor runs app:doctor as the binary does, with args after the
// command name; the process environment (t.Setenv) wins over the file.
func runDoctor(t *testing.T, args ...string) (string, error) {
	t.Helper()
	argv := append([]string{"web", doctor.Command}, args...)
	options := bootstrap.Options()
	doctor.Prepare(&options, argv)
	app, err := laravel.New(options)
	if err != nil {
		return err.Error(), err
	}
	defer app.Close()
	var out bytes.Buffer
	err = app.Call(t.Context(), console.New(nil, &out, &out), argv[1:]...)

	return out.String(), err
}

const exampleEnv = "--env-file=../../deploy/env.production.example,../../deploy/backup.env.example"

// clearExampleEnv takes every variable the production examples set out of
// the environment for this test, so the doctor reads the examples' values:
// an env file never overrides a variable that is already set, and CI sets
// DATABASE_URL for the whole job.
func clearExampleEnv(t *testing.T) {
	t.Helper()
	for _, file := range []string{"../../deploy/env.production.example", "../../deploy/backup.env.example"} {
		vars, err := godotenv.Read(file)
		if err != nil {
			t.Fatal(err)
		}
		for name := range vars {
			old, had := os.LookupEnv(name)
			if !had {
				continue
			}
			if err := os.Unsetenv(name); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Setenv(name, old) })
		}
	}
}

// fillIn sets, for this test, what an operator fills into the production
// example: every REPLACE value (the same one to the same value, so the
// database password matches DATABASE_URL's), a fresh APP_KEY and an age
// key of its own, all made now and thrown away, as CI does.
func fillIn(t *testing.T) {
	t.Helper()
	clearExampleEnv(t)
	random := func(n int) []byte {
		b := make([]byte, n)
		if _, err := rand.Read(b); err != nil {
			t.Fatal(err)
		}
		return b
	}
	placeholder := regexp.MustCompile(`REPLACE[A-Za-z0-9_\-]*`)
	made := map[string]string{}
	for _, file := range []string{"../../deploy/env.production.example", "../../deploy/backup.env.example"} {
		vars, err := godotenv.Read(file)
		if err != nil {
			t.Fatal(err)
		}
		for name, value := range vars {
			if !strings.Contains(value, "REPLACE") {
				continue
			}
			t.Setenv(name, placeholder.ReplaceAllStringFunc(value, func(p string) string {
				if made[p] == "" {
					made[p] = hex.EncodeToString(random(16))
				}
				return made[p]
			}))
		}
	}
	t.Setenv("APP_KEY", "base64:"+base64.StdEncoding.EncodeToString(random(32)))
	t.Setenv("EMAIL_HMAC_KEY", base64.StdEncoding.EncodeToString(random(32)))
	identity, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("BACKUP_AGE_RECIPIENTS", identity.Recipient().String())
}

// The production example, filled in, passes the doctor (offline), with
// the stubs allowed as in CI; the doctor says so.
func TestTheProductionExamplePassesTheDoctorFilledIn(t *testing.T) {
	t.Setenv("LEGAL_ALLOW_STUBS", "true")
	fillIn(t)
	out, err := runDoctor(t, exampleEnv, "--offline")
	if err != nil {
		t.Fatalf("app:doctor failed: %v\n%s", err, out)
	}
	for _, want := range []string{"ready for production", "LEGAL_ALLOW_STUBS is on", "billing is off"} {
		if !strings.Contains(out, want) {
			t.Errorf("the doctor didn't say %q:\n%s", want, out)
		}
	}
}

// The example as committed, its placeholders in place, fails.
func TestTheUnfilledExampleFailsTheDoctor(t *testing.T) {
	clearExampleEnv(t)
	t.Setenv("LEGAL_ALLOW_STUBS", "true")
	out, err := runDoctor(t, exampleEnv, "--offline")
	if err == nil {
		t.Fatalf("app:doctor passed the unfilled example:\n%s", out)
	}
	for _, want := range []string{
		"APP_KEY is a key published in the NewsGeister repository",
		"EMAIL_HMAC_KEY is the example's placeholder",
		"METRICS_TOKEN is the example's placeholder",
		"POSTGRES_PASSWORD still has the example's placeholder",
		"DATABASE_URL still has the example's placeholder",
		"BACKUP_SECRET_ACCESS_KEY still has the example's placeholder",
		"LEGAL_NAME still has the example's placeholder",
		"all-zero key",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the doctor didn't say %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "not-a-real") {
		t.Errorf("the doctor quoted a value:\n%s", out)
	}
}

func TestTheDoctorRefusesWhatProductionMustNotRunWith(t *testing.T) {
	appKey := "base64:" + base64.StdEncoding.EncodeToString([]byte("thirty-two bytes of an app key!!"))
	for _, c := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{"stub legal pages", map[string]string{}, "are still stubs"},
		{"not production", map[string]string{"APP_ENV": "local"}, `APP_ENV is "local"`},
		{"debug", map[string]string{"APP_DEBUG": "true"}, "APP_DEBUG is on"},
		{"http", map[string]string{"APP_URL": "http://news.example.org"}, "served over https"},
		{"localhost", map[string]string{"APP_URL": "https://localhost"}, "isn't the public name"},
		{"log mailer", map[string]string{"MAIL_MAILER": "log"}, `MAIL_MAILER is "log"`},
		{"no webhook", map[string]string{"MAIL_EUSEND_WEBHOOK_SECRET": ""}, "MAIL_EUSEND_WEBHOOK_SECRET is empty"},
		{"resend without webhook", map[string]string{"MAIL_MAILER": "resend", "RESEND_API_KEY": "re_not_a_real_key_0000000"}, "MAIL_RESEND_WEBHOOK_SECRET is empty"},
		{"no backups", map[string]string{"BACKUP_BUCKET": "", "BACKUP_AGE_RECIPIENTS": ""}, "backups aren't set up"},
		{"no restore key", map[string]string{"BACKUP_AGE_IDENTITY_FILE": ""}, "BACKUP_AGE_IDENTITY_FILE is empty"},
		{"bad recipient", map[string]string{"BACKUP_AGE_RECIPIENTS": "AGE-SECRET-KEY-1NOTAKEY"}, "isn't an age public key"},
		{"backups kept too long", map[string]string{"BACKUP_KEEP_MONTHLY": "12"}, "longer than the privacy policy says"},
		{"no operator", map[string]string{"LEGAL_NAME": ""}, "LEGAL_NAME"},
		{"bad DSN", map[string]string{"SENTRY_DSN": "not a dsn"}, "SENTRY_DSN"},
		{"test Mollie key", map[string]string{"MOLLIE_API_KEY": "test_not_a_real_key_000000000000"}, "not a live key"},
		{"the example's app key", map[string]string{"APP_KEY": services.PublicAppKeys[0]}, "APP_KEY is a key published"},
		{"a short app key", map[string]string{"APP_KEY": "base64:" + base64.StdEncoding.EncodeToString([]byte("sixteen bytes!!!"))}, "APP_KEY is 16 bytes; it needs 32"},
		{"a short email key", map[string]string{"EMAIL_HMAC_KEY": "short-email-key"}, "EMAIL_HMAC_KEY is 15 bytes"},
		{"the app key decoded", map[string]string{"APP_KEY": appKey, "EMAIL_HMAC_KEY": "thirty-two bytes of an app key!!"}, "EMAIL_HMAC_KEY is APP_KEY"},
		{"the app key as written", map[string]string{"APP_KEY": appKey, "EMAIL_HMAC_KEY": appKey}, "EMAIL_HMAC_KEY is APP_KEY"},
		{"a short metrics token", map[string]string{"METRICS_TOKEN": "short-token"}, "METRICS_TOKEN is 11 characters"},
		{"a short database password", map[string]string{"POSTGRES_PASSWORD": "hunter2"}, "POSTGRES_PASSWORD is 7 characters"},
		{"a placeholder left", map[string]string{"AWS_SECRET_ACCESS_KEY": "REPLACE-me"}, "AWS_SECRET_ACCESS_KEY still has the example's placeholder"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.name != "stub legal pages" {
				t.Setenv("LEGAL_ALLOW_STUBS", "true")
			}
			fillIn(t)
			for k, v := range c.env {
				t.Setenv(k, v)
			}
			out, err := runDoctor(t, exampleEnv, "--offline")
			if err == nil {
				t.Fatalf("app:doctor passed:\n%s", out)
			}
			if !strings.Contains(out, c.want) {
				t.Errorf("the doctor didn't say %q:\n%s", c.want, out)
			}
		})
	}
}

// Every APP_KEY written in the repository is one production refuses.
func TestEveryAppKeyInTheRepositoryIsRefused(t *testing.T) {
	files, err := osexec.Command("git", "-C", "../..", "ls-files").Output()
	if err != nil {
		t.Skipf("no git: %v", err)
	}
	key := regexp.MustCompile(`APP_KEY["']?\s*[:=]\s*["']?(base64:[A-Za-z0-9+/=]{20,})`)
	found := 0
	for _, file := range strings.Fields(string(files)) {
		body, err := os.ReadFile("../../" + file)
		if err != nil {
			continue
		}
		for _, m := range key.FindAllSubmatch(body, -1) {
			found++
			if !slices.Contains(services.PublicAppKeys, string(m[1])) {
				t.Errorf("%s has an APP_KEY that isn't in services.PublicAppKeys", file)
			}
		}
	}
	if found == 0 {
		t.Error("found no APP_KEY in the repository; the pattern is wrong")
	}
}

// Before the first deploy's migrate every migration is pending: a note.
// --require-migrated, run after it, makes one a problem.
func TestTheDoctorNotesMigrationsUnlessTheyMustHaveRun(t *testing.T) {
	client := tests.New(t)
	if _, err := db.Exec(client.Context(), `delete from migrations where migration = (select max(migration) from migrations)`); err != nil {
		t.Fatal(err)
	}
	client.Command("app:doctor").AssertErrorOutputContains("migrations haven't run yet").
		AssertErrorOutputMissing("the database:")
	client.Command("app:doctor --require-migrated").AssertFailed().
		AssertErrorOutputContains("the database: 1 migrations haven't run")
}

// The secret key in an error is never printed whole.
func TestTheDoctorNeverPrintsAKey(t *testing.T) {
	t.Setenv("LEGAL_ALLOW_STUBS", "true")
	fillIn(t)
	t.Setenv("BACKUP_AGE_RECIPIENTS", "AGE-SECRET-KEY-1QQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQSECRET")
	out, _ := runDoctor(t, exampleEnv, "--offline")
	if strings.Contains(out, "SECRET\n") || strings.Contains(out, "QQQQQQQQQQQQQQQQQQQQQQQQQQQQ") {
		t.Errorf("the doctor printed the key:\n%s", out)
	}
}

func setMail(t *testing.T, client *laraveltest.Client, c store.MailCounts) {
	t.Helper()
	ctx := client.Context()
	if _, err := db.Exec(ctx, `delete from mail_stats_daily`); err != nil {
		t.Fatal(err)
	}
	if err := services.From(ctx).Store.CountMail(ctx, c); err != nil {
		t.Fatal(err)
	}
}

func TestTheOverviewWarnsAboutBouncesAndComplaints(t *testing.T) {
	client := tests.New(t)
	admin := asAdmin(client)
	// Too few emails to tell.
	setMail(t, client, store.MailCounts{Sent: 50, Bounced: 10})
	admin.Get("/admin").AssertOK().AssertPropMissing("warnings.0")

	setMail(t, client, store.MailCounts{Sent: 1000, Bounced: 30, Complained: 2})
	admin.Get("/admin").AssertOK().
		AssertProp("warnings.0.key", "mail-bounces").
		AssertProp("warnings.1.key", "mail-complaints")

	setMail(t, client, store.MailCounts{Sent: 1000, Bounced: 5})
	admin.Get("/admin").AssertOK().AssertPropMissing("warnings.0")
}

// monitor:check emails the admins when a warning starts, at most once an
// hour, and once more when it clears.
func TestMonitorCheckEmailsAWarningOnceAndWhenItClears(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	client.Create(factories.User.State(factories.Admin))
	client.Create(factories.User) // not an admin

	client.Command("monitor:check").AssertSuccessful()
	emails.AssertNothingSent()

	setMail(t, client, store.MailCounts{Sent: 1000, Bounced: 50})
	client.Command("monitor:check").AssertSuccessful()
	emails.AssertSentTimes[monitoring.Alert](1)
	alert := emails.Sent[monitoring.Alert]()[0].Mailable
	if !strings.HasPrefix(alert.Subject, "Warning: ") || !strings.Contains(alert.Lines[0], "bounced") {
		t.Errorf("the alert: %q, %q", alert.Subject, alert.Lines)
	}

	client.Travel(5 * time.Minute)
	client.Command("monitor:check").AssertSuccessful()
	emails.AssertSentTimes[monitoring.Alert](1)

	setMail(t, client, store.MailCounts{Sent: 1000})
	client.Travel(5 * time.Minute)
	client.Command("monitor:check").AssertSuccessful()
	emails.AssertSentTimes[monitoring.Alert](2)
	if cleared := emails.Sent[monitoring.Alert]()[1].Mailable; !strings.HasPrefix(cleared.Subject, "Cleared: ") {
		t.Errorf("the second email: %q", cleared.Subject)
	}

	// Back within the hour: mailed when the hour since the first is up.
	setMail(t, client, store.MailCounts{Sent: 1000, Bounced: 50})
	client.Travel(5 * time.Minute)
	client.Command("monitor:check").AssertSuccessful()
	emails.AssertSentTimes[monitoring.Alert](2)
	client.Travel(time.Hour)
	client.Command("monitor:check").AssertSuccessful()
	emails.AssertSentTimes[monitoring.Alert](3)
}

func TestTheOverviewAndTheAlertsShareTheirWarnings(t *testing.T) {
	client := tests.New(t)
	client.Create(factories.User.State(factories.Admin))
	setMail(t, client, store.MailCounts{Sent: 1000, Complained: 5})
	state, err := admin.Load(client.Context(), client.Now())
	if err != nil {
		t.Fatal(err)
	}
	if w := state.Warnings(); len(w) != 1 || w[0].Key != "mail-complaints" {
		t.Errorf("warnings: %+v", w)
	}
}

func TestMetricsGroupRoutesWithoutTheirIDs(t *testing.T) {
	for path, want := range map[string]string{
		"/":                     "guest",
		"/login":                "guest",
		"/stream":               "stream",
		"/items/12345/open":     "item",
		"/items/12345/vote":     "vote",
		"/friends/search":       "search",
		"/@ana":                 "public",
		"/@ana/recommendations": "public",
		"/webhooks/mail/resend": "webhooks",
		"/billing/webhook":      "webhooks",
		"/admin/jobs":           "admin",
		"/ready":                "health",
		"/build/assets/app.js":  "assets",
		"/no-such-page/1":       "other",
	} {
		if got := monitoring.Group(path); got != want {
			t.Errorf("Group(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestTheMetricsEndpointCountsRequestsAndAsksForItsToken(t *testing.T) {
	client := tests.New(t)
	client.Get("/login").AssertOK()

	server := httptest.NewServer(monitoring.Handler("scrape-token"))
	defer server.Close()
	res, err := http.Get(server.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("without the token: %d", res.StatusCode)
	}
	req, _ := http.NewRequest(http.MethodGet, server.URL+"/metrics", nil)
	req.Header.Set("Authorization", "Bearer scrape-token")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("with the token: %d", res.StatusCode)
	}
	for _, want := range []string{`newsgeister_http_requests_total{group="guest",method="GET",status="2xx"}`, "go_goroutines"} {
		if !strings.Contains(string(body), want) {
			t.Errorf("the metrics have no %s", want)
		}
	}
	if strings.Contains(string(body), "@example.com") || strings.Contains(string(body), "/items/") {
		t.Error("the metrics carry a path or an address")
	}
	if err := monitoring.ReadDatabase(client.Context()); err != nil {
		t.Errorf("reading the database's numbers: %v", err)
	}
	_ = metrics.Registry
}

// Error reports lose the user, cookies, body, query string and headers,
// and any address or key in the texts that stay.
func TestErrorReportsAreScrubbed(t *testing.T) {
	event := &sentry.Event{
		Message: "mail to ana@example.com failed with key sk-ant-api03-abcdefghijklmnopqrstuvwxyz",
		User:    sentry.User{ID: "7", Email: "ana@example.com", IPAddress: "203.0.113.7"},
		Request: &sentry.Request{
			URL: "https://news.example.org/reset-password/tok?email=ana%40example.com", Method: "POST",
			Data: "password=hunter2", Cookies: "newsgeister_session=abc", QueryString: "email=ana%40example.com",
			Headers: map[string]string{"Cookie": "newsgeister_session=abc", "Authorization": "Bearer abc", "Content-Type": "text/html"},
		},
		Exception: []sentry.Exception{{Type: "*errors.errorString", Value: "smtp: 550 <ana@example.com>: no such user"}},
		Tags:      map[string]string{"to": "ana@example.com"},
		Contexts:  map[string]sentry.Context{"job": {"payload": "whsec_c2VjcmV0c2VjcmV0c2VjcmV0", "n": 3}},
	}
	out := monitoring.Scrub(event, nil)
	text := strings.Join([]string{out.Message, out.Exception[0].Value, out.Tags["to"], out.Request.URL, out.Request.Data,
		out.Request.Cookies, out.Request.QueryString, out.Contexts["job"]["payload"].(string)}, " | ")
	for _, leaked := range []string{"ana@example.com", "ana%40", "sk-ant", "hunter2", "session=abc", "whsec_"} {
		if strings.Contains(text, leaked) {
			t.Errorf("%q leaked: %s", leaked, text)
		}
	}
	if !out.User.IsEmpty() || len(out.Request.Headers) != 1 || out.Request.Headers["Content-Type"] != "text/html" {
		t.Errorf("user %+v, headers %v", out.User, out.Request.Headers)
	}
}

func TestLogLinesCarryNoAddressOrKey(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(redact.NewHandler(slog.NewJSONHandler(&buf, nil)))
	logger.With("to", "ana@example.com").Error("Sending to bob@example.com failed.",
		"error", errors.New("550 <cleo@example.com>"), slog.Group("job", "key", "re_abcdefghijklmnop1234"), "n", 3)
	line := buf.String()
	for _, leaked := range []string{"ana@", "bob@", "cleo@", "re_abc"} {
		if strings.Contains(line, leaked) {
			t.Errorf("%q in the log line: %s", leaked, line)
		}
	}
	if !strings.Contains(line, `"n":3`) {
		t.Errorf("a number was lost: %s", line)
	}
}

// With a browser DSN, pages get it and the policy lets the browser send
// to its origin; without one, neither.
func TestBrowserErrorTrackingNeedsItsDSN(t *testing.T) {
	client := tests.New(t)
	res := client.Get("/login").AssertOK().AssertProp("errorTracking", nil)
	if strings.Contains(res.Header.Get("Content-Security-Policy"), "sentry") {
		t.Error("the policy names a tracker without a DSN")
	}

	client = tests.New(t, laraveltest.Env(map[string]string{"SENTRY_BROWSER_DSN": "https://publickey@o1.ingest.sentry.example/42"}))
	res = client.Get("/login").AssertOK().
		AssertProp("errorTracking.dsn", "https://publickey@o1.ingest.sentry.example/42").
		AssertProp("errorTracking.environment", "testing")
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "connect-src 'self' https://o1.ingest.sentry.example") {
		t.Errorf("the policy: %s", csp)
	}
}

// Without SENTRY_DSN nothing is set up to send.
func TestServerErrorTrackingIsOffWithoutADSN(t *testing.T) {
	tests.New(t)
	if monitoring.TrackingOn() {
		t.Error("a Sentry client exists without SENTRY_DSN")
	}
	monitoring.Report(context.Background(), errors.New("nothing to send it to"))
}

// With SENTRY_DSN, an error goes to that service, scrubbed: a local
// server stands in for it.
func TestAnErrorReachesTheTrackerScrubbed(t *testing.T) {
	received := make(chan string, 4)
	tracker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received <- r.URL.Path + "\n" + string(body)
	}))
	defer tracker.Close()
	t.Cleanup(func() { _ = sentry.Init(sentry.ClientOptions{}) })

	var logs bytes.Buffer
	env := config.NewEnv(map[string]string{"SENTRY_DSN": strings.Replace(tracker.URL, "http://", "http://publickey@", 1) + "/42", "APP_ENV": "testing"})
	handler, err := monitoring.Tracking(slog.NewJSONHandler(&logs, nil), env)
	if err != nil {
		t.Fatal(err)
	}
	slog.New(handler).Error("Sending the digest to ana@example.com failed.", "error", errors.New("550 <ana@example.com>"))
	monitoring.Report(context.Background(), errors.New("token sk-ant-api03-abcdefghijklmnopqrstuvwxyz for bob@example.com"))

	// The report goes at once; the error line as a log event when flushed.
	sentry.Flush(3 * time.Second)
	got := 0
	for done := false; !done; {
		select {
		case event := <-received:
			got++
			if !strings.Contains(event, "/api/42/") {
				t.Errorf("sent to %s", strings.SplitN(event, "\n", 2)[0])
			}
			for _, leaked := range []string{"ana@example.com", "bob@example.com", "sk-ant"} {
				if strings.Contains(event, leaked) {
					t.Errorf("%q reached the tracker", leaked)
				}
			}
		case <-time.After(500 * time.Millisecond):
			done = true
		}
	}
	if got < 2 {
		t.Errorf("%d events reached the tracker, want the report and the error line", got)
	}
	if strings.Contains(logs.String(), "ana@example.com") {
		t.Errorf("the log line has the address: %s", logs.String())
	}
}

// A token in a request's path (a password reset, an invite, a digest
// link) never reaches the tracker: the event's URL and the error line's
// path are the route's pattern.
func TestATokenInThePathNeverReachesTheTracker(t *testing.T) {
	const token = "f3a9c2e17b5d4e0c9a8b7c6d5e4f3a2b1c0d9e8f7a6b5c4d3e2f1a0b9c8d7e6f"
	out := monitoring.Scrub(&sentry.Event{Request: &sentry.Request{URL: "https://news.example.org/reset-password/" + token + "?email=a%40b.c"}}, nil)
	if out.Request.URL != "https://news.example.org/reset-password/{token}" {
		t.Errorf("the event's URL: %s", out.Request.URL)
	}

	received := make(chan string, 4)
	tracker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received <- string(body)
	}))
	defer tracker.Close()
	t.Cleanup(func() { _ = sentry.Init(sentry.ClientOptions{}) })
	var logs bytes.Buffer
	env := config.NewEnv(map[string]string{"SENTRY_DSN": strings.Replace(tracker.URL, "http://", "http://publickey@", 1) + "/42", "APP_ENV": "testing"})
	handler, err := monitoring.Tracking(slog.NewJSONHandler(&logs, nil), env)
	if err != nil {
		t.Fatal(err)
	}
	// What the framework logs for a request that failed.
	slog.New(handler).Error("boom", "method", "POST", "path", "/reset-password/"+token)
	slog.New(handler).Error("boom", "method", "GET", "path", "/items/12345/open")
	sentry.Flush(3 * time.Second)
	var bodies []string
	for done := false; !done; {
		select {
		case body := <-received:
			bodies = append(bodies, body)
		case <-time.After(500 * time.Millisecond):
			done = true
		}
	}
	all := strings.Join(bodies, "\n")
	if len(bodies) == 0 || !strings.Contains(all, "/reset-password/{token}") || !strings.Contains(all, "/items/{id}/open") {
		t.Errorf("the tracker didn't get the route patterns: %s", all)
	}
	if strings.Contains(all, token) || strings.Contains(logs.String(), token) {
		t.Error("the reset token reached the tracker or the log")
	}
}

// Every route with a secret in its path is one internal/redact knows.
func TestEveryTokenRouteIsRedacted(t *testing.T) {
	source, err := os.ReadFile("../../routes/web.go")
	if err != nil {
		t.Fatal(err)
	}
	route := regexp.MustCompile(`route\.\w+\("(/[^"]*\{(?:token|code|hash)\}[^"]*)"`)
	found := route.FindAllStringSubmatch(string(source), -1)
	if len(found) < 7 {
		t.Fatalf("found %d token routes in routes/web.go", len(found))
	}
	for _, m := range found {
		path := regexp.MustCompile(`\{\w+\}`).ReplaceAllString(m[1], "s3cr3t0k3n")
		if got := redact.Text("path=" + path); strings.Contains(got, "s3cr3t0k3n") {
			t.Errorf("%s: %s keeps its secret", m[1], got)
		}
	}
}
