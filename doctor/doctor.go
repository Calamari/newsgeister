// Package doctor checks a production configuration before it goes live:
// `web app:doctor` (docs/how-to/deploy.md). It changes nothing: it reads
// the settings, and, unless --offline, asks the database and the storage
// buckets whether they answer.
//
// With --env-file it reads those files (comma-separated, later ones win)
// instead of .env, the process environment still winning, so CI can check
// deploy/env.production.example with deploy/backup.env.example.
// The app's own start-up checks, which would otherwise stop the program
// before the command runs, are collected and reported with the doctor's.
package doctor

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/getsentry/sentry-go"
	"github.com/joho/godotenv"
	laravel "go.laravel.com"
	"go.laravel.com/config"
)

// Command is the doctor's command name.
const Command = "app:doctor"

// Finding is one thing the doctor found: a problem stops the deploy, a
// note only says what is off.
type Finding struct {
	Problem bool
	Text    string
}

func problem(format string, args ...any) Finding {
	return Finding{Problem: true, Text: fmt.Sprintf(format, args...)}
}

func note(format string, args ...any) Finding {
	return Finding{Text: fmt.Sprintf(format, args...)}
}

// Problems counts the findings that stop the deploy.
func Problems(findings []Finding) int {
	n := 0
	for _, f := range findings {
		if f.Problem {
			n++
		}
	}

	return n
}

// boot holds the start-up checks' errors in doctor mode, and envErr a
// problem reading --env-file.
var (
	boot   error
	envErr error
	env    *config.Env
	vars   map[string]string
)

// Vars are the settings by name, for the checks that look at every one.
func Vars() map[string]string {
	if vars == nil {
		vars = environment(nil)
		if dotenv, err := godotenv.Read(".env"); err == nil {
			vars = environment(dotenv)
		}
	}

	return vars
}

// Boot is what the app's start-up checks refused.
func Boot() error { return errors.Join(envErr, boot) }

// Env is the environment the app was built from, in doctor mode.
func Env() *config.Env { return env }

// Requested reports whether args (os.Args) run the doctor.
func Requested(args []string) bool {
	return len(args) > 1 && args[1] == Command
}

// Prepare changes options for a doctor run: the environment comes from
// --env-file when given, and the start-up checks report to the doctor
// instead of stopping the program.
func Prepare(options *laravel.Options, args []string) {
	boot, envErr, env, vars = nil, nil, nil, nil
	if files := envFile(args); files != "" {
		read, err := readEnv(strings.Split(files, ","))
		if err != nil {
			envErr = err
		} else {
			vars = read
			options.Env = config.NewEnv(read)
		}
	}
	if register := options.Register; register != nil {
		options.Register = func(app *laravel.Registrar) error {
			env = app.Env()
			boot = register(app)
			return nil
		}
	}
}

// envFile is the value of --env-file in args.
func envFile(args []string) string {
	for i, arg := range args {
		name, value, hasValue := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if !strings.HasPrefix(arg, "-") || name != "env-file" {
			continue
		}
		if hasValue {
			return value
		}
		if i+1 < len(args) {
			return args[i+1]
		}
	}

	return ""
}

// readEnv is the environment of the files, later ones over earlier ones,
// with the process environment over them; .env plays no part.
func readEnv(files []string) (map[string]string, error) {
	read := map[string]string{}
	for _, file := range files {
		file = strings.TrimSpace(file)
		vars, err := godotenv.Read(file)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil, fmt.Errorf("doctor: --env-file %s doesn't exist", file)
			}
			return nil, fmt.Errorf("doctor: --env-file %s: %w", file, err)
		}
		maps.Copy(read, vars)
	}

	return environment(read), nil
}

// environment is vars with the process environment over them.
func environment(vars map[string]string) map[string]string {
	out := maps.Clone(vars)
	if out == nil {
		out = map[string]string{}
	}
	for _, pair := range os.Environ() {
		if name, value, ok := strings.Cut(pair, "="); ok {
			out[name] = value
		}
	}

	return out
}

// Settings are what the static checks look at, read by the caller from
// the app's configuration and services.
type Settings struct {
	Env    *config.Env
	Config *config.Config
	// Vars are all the settings by name (Vars).
	Vars map[string]string
	// MissingMailHooks are the webhook secrets of the mailers in use that
	// aren't set.
	MissingMailHooks []string
	// Backups says whether backups can run, and whether the restore test
	// has a key.
	Backups, RestoreTest bool
	// Disks are the storage disks the app uses, by purpose.
	Disks map[string]string
}

// Static checks the settings without touching anything outside the
// process.
func Static(s Settings) []Finding {
	env, cfg := s.Env, s.Config
	var out []Finding
	if cfg.App.Env != config.Production {
		out = append(out, problem("APP_ENV is %q; the doctor checks a production configuration (APP_ENV=production)", cfg.App.Env))
	}
	if cfg.App.Debug {
		out = append(out, problem("APP_DEBUG is on; it shows stack traces and settings to anyone who triggers an error"))
	}
	if cfg.App.Key == "" {
		out = append(out, problem("APP_KEY is empty: sessions and signed links need it (`web key:generate --show` prints one)"))
	}
	if env.String("EMAIL_HMAC_KEY", "") == "" {
		out = append(out, problem("EMAIL_HMAC_KEY is empty: the opt-out list and the bounce list are kept under it"))
	}
	out = append(out, placeholders(s.Vars)...)
	out = append(out, appURL(cfg.App.URL)...)
	if env.String("DATABASE_URL", "") == "" {
		out = append(out, problem("DATABASE_URL is empty"))
	}
	switch password := env.String("POSTGRES_PASSWORD", ""); {
	case password == "":
		out = append(out, note("POSTGRES_PASSWORD is empty: fine for a database outside deploy/compose.yml, which needs it"))
	case len(password) < MinDatabasePassword && !strings.Contains(password, Placeholder):
		out = append(out, problem("POSTGRES_PASSWORD is %d characters; it needs at least %d (`openssl rand -hex 16`)", len(password), MinDatabasePassword))
	}
	if strings.Contains(env.String("BACKUP_AGE_RECIPIENTS", ""), ExampleRecipient) {
		out = append(out, problem("BACKUP_AGE_RECIPIENTS has the example's all-zero key, which nobody can decrypt: put the operator's and the restore test's public keys (`web backup:keygen`)"))
	}
	if !s.Backups {
		out = append(out, problem("backups aren't set up: set BACKUP_BUCKET (and its credentials) and BACKUP_AGE_RECIPIENTS (docs/how-to/backups.md)"))
	} else if !s.RestoreTest {
		out = append(out, problem("BACKUP_AGE_IDENTITY_FILE is empty: the weekly restore test can't decrypt a backup"))
	}
	out = append(out, mail(env, cfg, s.MissingMailHooks)...)
	if env.Bool("LEGAL_ALLOW_STUBS", false) {
		out = append(out, note("LEGAL_ALLOW_STUBS is on: the legal pages may still be stubs; the public app must not run with it (docs/how-to/launch.md)"))
	}
	if env.String("MOLLIE_API_KEY", "") == "" {
		out = append(out, note("billing is off (no MOLLIE_API_KEY); docs/how-to/billing.md says how to turn it on"))
	}
	if dsn := env.String("SENTRY_DSN", ""); dsn == "" {
		out = append(out, note("SENTRY_DSN is empty: errors are only logged, nothing reports them (docs/how-to/monitoring.md)"))
	} else if _, err := sentry.NewDsn(dsn); err != nil {
		out = append(out, problem("SENTRY_DSN isn't a DSN: %v", err))
	}
	if dsn := env.String("SENTRY_BROWSER_DSN", ""); dsn != "" {
		if _, err := sentry.NewDsn(dsn); err != nil {
			out = append(out, problem("SENTRY_BROWSER_DSN isn't a DSN: %v", err))
		}
	}
	out = append(out, metrics(env)...)
	for _, purpose := range slices.Sorted(maps.Keys(s.Disks)) {
		disk := s.Disks[purpose]
		if d, ok := cfg.Filesystems.Disks[disk]; ok {
			if _, local := d.(config.LocalDisk); local {
				out = append(out, note("%s are kept on the local disk %q; a bucket keeps them off the VM's disk", purpose, disk))
			}
		}
	}

	return out
}

// MinDatabasePassword is the shortest POSTGRES_PASSWORD the doctor takes.
const MinDatabasePassword = 16

// Placeholder marks a value the operator must replace
// (deploy/env.production.example).
const Placeholder = "REPLACE"

// ExampleRecipient is the all-zero age key of the example, which encrypts
// to nobody.
const ExampleRecipient = "age1qqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqq5cu47z"

// placeholders finds the example's REPLACE values still in place. APP_KEY,
// EMAIL_HMAC_KEY and METRICS_TOKEN are the app's own start-up checks.
func placeholders(vars map[string]string) []Finding {
	var out []Finding
	for _, name := range slices.Sorted(maps.Keys(vars)) {
		if name == "APP_KEY" || name == "EMAIL_HMAC_KEY" || name == "METRICS_TOKEN" {
			continue
		}
		if strings.Contains(vars[name], Placeholder) {
			out = append(out, problem("%s still has the example's placeholder: replace it (docs/how-to/deploy.md)", name))
		}
	}

	return out
}

func appURL(raw string) []Finding {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return []Finding{problem("APP_URL %q isn't an address; links in emails start with it", raw)}
	}
	var out []Finding
	if u.Scheme != "https" {
		out = append(out, problem("APP_URL is %s; production is served over https", raw))
	}
	if host := u.Hostname(); host == "localhost" || strings.HasSuffix(host, ".localhost") || isIP(host) {
		out = append(out, problem("APP_URL %s isn't the public name of the app", raw))
	}

	return out
}

func isIP(host string) bool { return net.ParseIP(host) != nil }

func mail(env *config.Env, cfg *config.Config, missingHooks []string) []Finding {
	var out []Finding
	switch cfg.Mail.Mailer {
	case "", "log", "array":
		out = append(out, problem("MAIL_MAILER is %q: no email would leave the server (sign-up links, password resets, digests)", cfg.Mail.Mailer))
	case "smtp":
		if host := env.String("MAIL_HOST", ""); host == "" || host == "localhost" || host == "mailpit" || isIP(host) && net.ParseIP(host).IsLoopback() {
			out = append(out, problem("MAIL_HOST is %q: that is a local catcher, not a mail provider", host))
		}
	}
	if from := cfg.Mail.FromAddress; from == "" {
		out = append(out, problem("MAIL_FROM_ADDRESS is empty"))
	}
	for _, name := range missingHooks {
		out = append(out, problem("%s is empty: bounces and complaints would go unheard, and a provider suspends senders who keep mailing them (docs/how-to/mail.md)", name))
	}
	if cfg.Mail.Mailer == "ses" || slices.Contains(cfg.Mail.Failover, "ses") && cfg.Mail.Mailer == "failover" {
		out = append(out, note("SES sends its bounces through SNS, which the app doesn't take; watch them in the SES console (docs/how-to/mail.md)"))
	}

	return out
}

func metrics(env *config.Env) []Finding {
	addr := env.String("METRICS_ADDR", "")
	if addr == "" {
		return []Finding{note("METRICS_ADDR is empty: no process serves metrics (docs/how-to/monitoring.md)")}
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return []Finding{problem("METRICS_ADDR %q isn't host:port", addr)}
	}
	if env.String("METRICS_TOKEN", "") == "" && host != "" && host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return []Finding{note("METRICS_ADDR %s has no METRICS_TOKEN: keep that port off the internet (deploy/compose.yml doesn't publish it)", addr)}
	}

	return nil
}

// Probe is one online check: what it looks at, and the check.
type Probe struct {
	Name  string
	Check func(context.Context) error
}

// Online runs the probes; each failure is a problem.
func Online(ctx context.Context, probes []Probe) []Finding {
	var out []Finding
	for _, p := range probes {
		if err := p.Check(ctx); err != nil {
			out = append(out, problem("%s: %v", p.Name, err))
		}
	}

	return out
}
