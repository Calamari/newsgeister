package services

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/internal/ai"
	"app/internal/ai/enrich"
	"app/internal/domain"
	"app/internal/images"
	"app/internal/ingest"
	"app/internal/ingest/expand"
	"app/internal/mailhooks"
	"app/internal/store"
	"app/mailers"
)

type Services struct {
	Ingest    ingest.Config
	Fetcher   Fetcher
	Client    *ingest.Client
	Store     *store.Store
	RawHTML   *RawHTML
	Processor *ingest.Processor
	// ExpanderWriter is the assistant that writes expander scripts; nil
	// while its provider is disabled. Expanders holds its limits.
	ExpanderWriter expand.Writer
	Expanders      Expanders
	// Images fetches articles' pictures; Pictures is where they are kept.
	Images   *images.Fetcher
	Pictures Pictures
	Sweeper  Sweeper
	Accounts Accounts
	AI       *AI
	// Enricher takes items from extracted to ready (signals, embedding,
	// clusters) and writes summaries.
	Enricher *enrich.Pipeline
	Eval     Eval
	Stream   Stream
	Agent    Agent
	Labels   Labels
	Social   Social
	Billing  Billing
	Legal    Legal
	Exports  Exports
	// PreviewMailer is the mailer the development previews (digest:preview)
	// send through: the default one when it is the log or Mailpit on this
	// machine, otherwise the log, so a preview never reaches a real inbox.
	PreviewMailer string
	// MailHooks are the bounce and complaint webhooks' verifiers, one per
	// provider whose signing secret is set.
	MailHooks map[string]*mailhooks.Verifier
	// Backups are the database backups' settings.
	Backups Backups
	// Metrics are the metrics endpoint's settings.
	Metrics Metrics
	// Tracking is the browser's error tracking.
	Tracking Tracking
}

// Social holds the settings of friends, recommendations and invites.
type Social struct {
	// EmailKey is the key of the address HMACs (EMAIL_HMAC_KEY). It must
	// never change: the opt-out list and open invites are kept under it.
	EmailKey []byte
	// InvitesOpenRegistration lets someone with an invite sign up while
	// sign-up is otherwise closed.
	InvitesOpenRegistration bool
	// InviteLifetime is how long an invite (by email or copied link) works.
	InviteLifetime time.Duration
	// Limits per person (a day unless said otherwise).
	RequestsPerDay        int
	RecommendationsPerDay int
	EmailInvitesPerDay    int
	CommentsPerMinute     int
	CommentsPerDay        int
	// InvitesPerAddress caps the invite emails to one address from anyone
	// in 30 days.
	InvitesPerAddress int
}

// Agent holds the limits of the Agent page.
type Agent struct {
	// Caps are the messages a person may send the language model agent a
	// day, per plan; quick answers don't count. Features read them through
	// the person's entitlements (models.User.Entitlements).
	Caps domain.AgentCaps
	// Retention is how long conversations are kept after their last
	// message.
	Retention time.Duration
}

// Labels holds the limits on labels that rules create.
type Labels struct {
	// MaxActive caps the active labels: every one costs a question per
	// article.
	MaxActive int
	// PerPersonPerDay caps the new labels one person's rules create a day.
	PerPersonPerDay int
	// BackfillWindow is how far back a new label is asked of stored
	// stories.
	BackfillWindow time.Duration
	// Translator writes labels' titles and descriptions in the app's other
	// languages; nil while its provider is disabled.
	Translator ai.LabelTranslator
}

// Stream holds the settings of the personal stream.
type Stream struct {
	// Window is how far back the stream looks for stories.
	Window time.Duration
	// TasteModel is the embedding model the taste is compared in, empty
	// when the configured model can't be cut to 256 dimensions.
	TasteModel string
	// SimulationTTL is how long the agent's simulations of rules share
	// the stories they read (stream.SharedSimulator); 0 shares nothing.
	SimulationTTL time.Duration
}

// Sweeper holds the settings of the job that re-queues items whose job was
// lost.
type Sweeper struct {
	// After is how long an unfinished item goes untouched before it counts
	// as lost. It must exceed the longest wait of a queued item job (its
	// backoff, a busy host's release, the staggered start after a fetch).
	After time.Duration
	// EnrichAfter is the same for items waiting for enrichment, which can
	// queue for hours behind a slow decider.
	EnrichAfter time.Duration
	// Limit is how many items one sweep re-queues.
	Limit int
}

// Expanders holds the assistant's limits (ADR 0012).
type Expanders struct {
	// DraftsPerDay is how many drafts one admin may ask the assistant for
	// in 24 hours (EXPANDER_DRAFTS_PER_DAY).
	DraftsPerDay int
	// MaxPageChars is how much of each sample page the model reads.
	MaxPageChars int
}

// Fetcher holds the settings of the fetcher loop (cmd/fetcher).
type Fetcher struct {
	// Concurrency is how many sources one fetcher fetches at a time.
	Concurrency int
	// BatchSize is how many due sources it claims at once.
	BatchSize int
	// Lease is how long a claimed source stays with its fetcher before
	// another may claim it (after a crash).
	Lease time.Duration
	// Idle is the pause between looks for due sources when none are due.
	Idle time.Duration
}

// Accounts holds the sign-up settings.
type Accounts struct {
	// RegistrationOpen lets anyone sign up; without it, sign-up pages say
	// that sign-up is closed (a later invite-only mode starts here).
	RegistrationOpen bool
}

func New(env *config.Env, app *laravel.App) Services {
	defaults := ingest.Defaults()
	duration := func(name string, fallback time.Duration) time.Duration {
		return env.Value(name, fallback, time.ParseDuration)
	}

	cfg := ingest.Config{
		UserAgent:            env.String("INGEST_USER_AGENT", defaults.UserAgent),
		Timeout:              duration("INGEST_TIMEOUT", defaults.Timeout),
		MaxBodyBytes:         int64(env.Int("INGEST_MAX_BODY_BYTES", int(defaults.MaxBodyBytes))),
		HostDelay:            duration("INGEST_HOST_DELAY", defaults.HostDelay),
		RobotsTTL:            defaults.RobotsTTL,
		AllowPrivateNetworks: env.Bool("INGEST_ALLOW_PRIVATE_NETWORKS", false),
		HTTPProxy:            env.Value("INGEST_HTTP_PROXY", (*url.URL)(nil), parseProxy),
		MinInterval:          duration("INGEST_MIN_INTERVAL", defaults.MinInterval),
		MaxInterval:          duration("INGEST_MAX_INTERVAL", defaults.MaxInterval),
		DefaultInterval:      defaults.DefaultInterval,
		FailuresUntilFailing: env.Int("INGEST_FAILURES_UNTIL_FAILING", defaults.FailuresUntilFailing),
		MaxEntryAge:          duration("INGEST_MAX_ENTRY_AGE", defaults.MaxEntryAge),
		DedupWindow:          defaults.DedupWindow,
		MaxHammingDistance:   defaults.MaxHammingDistance,
		MinDedupWords:        defaults.MinDedupWords,
		MinFeedWords:         env.Int("INGEST_MIN_FEED_WORDS", defaults.MinFeedWords),
		ArticleMaxWait:       duration("INGEST_ARTICLE_MAX_WAIT", defaults.ArticleMaxWait),
	}

	st := store.New(func(ctx context.Context) store.DB { return db.From(ctx) }, date.Now)
	st.Raw = rawConnection
	client := ingest.NewClient(cfg, st)
	raw := &RawHTML{
		Disk:      rawHTMLDisk(env, app.Config().Filesystems.Disks),
		Retention: time.Duration(env.Int("RAW_HTML_RETENTION_DAYS", int(domain.RetainRawHTML/domain.Day))) * domain.Day,
	}

	pictures := newPictures(env, app.Config().Filesystems.Disks)

	models := newAI(env, app.Config().App.Env, st)
	enricher, err := models.Pipeline(st,
		env.Value("CLUSTER_THRESHOLD", 0.85, parseShare),
		duration("CLUSTER_WINDOW", 48*time.Hour))
	if err != nil {
		panic(fmt.Errorf("SIGNALS_SCORER: %w", err))
	}

	return Services{
		AI:       models,
		Enricher: enricher,
		Eval:     Eval{DailySample: env.Int("EVAL_DAILY_SAMPLE", 10)},
		Agent: Agent{
			Caps: domain.AgentCaps{
				// AGENT_DAILY_MESSAGES is the older name of the free cap.
				Free: env.Int("AGENT_DAILY_MESSAGES_FREE", env.Int("AGENT_DAILY_MESSAGES", domain.DefaultAgentCaps.Free)),
				Paid: env.Int("AGENT_DAILY_MESSAGES_PAID", domain.DefaultAgentCaps.Paid),
			},
			Retention: domain.RetainAgentConversations,
		},
		Labels: Labels{
			MaxActive:       env.Int("LABELS_MAX_ACTIVE", 60),
			PerPersonPerDay: env.Int("LABELS_PER_DAY", 3),
			BackfillWindow:  7 * 24 * time.Hour,
			Translator:      models.LabelTranslator(),
		},
		Ingest:         cfg,
		ExpanderWriter: models.ExpanderWriter(),
		Expanders: Expanders{
			DraftsPerDay: env.Int("EXPANDER_DRAFTS_PER_DAY", 20),
			MaxPageChars: models.Config.Tasks[ai.TaskExpanderDraft].Int("max_page_chars", 40000),
		},
		Fetcher: Fetcher{
			Concurrency: env.Int("FETCHER_CONCURRENCY", 4),
			BatchSize:   env.Int("FETCHER_BATCH_SIZE", 10),
			Lease:       duration("FETCHER_LEASE", 10*time.Minute),
			Idle:        duration("FETCHER_IDLE", 15*time.Second),
		},
		Client:   client,
		Store:    st,
		RawHTML:  raw,
		Pictures: pictures,
		Images:   newImageFetcher(env, client, st, pictures, cfg),
		Processor: &ingest.Processor{
			Config:      cfg,
			Client:      client,
			Store:       st,
			Raw:         raw,
			Transaction: db.Transaction,
			ExpandLimits: expand.Limits{
				MaxSteps:  uint64(env.Int("EXPANDER_MAX_STEPS", int(expand.DefaultLimits().MaxSteps))),
				Timeout:   duration("EXPANDER_TIMEOUT", expand.DefaultLimits().Timeout),
				MaxLinks:  expand.DefaultLimits().MaxLinks,
				MaxOutput: expand.DefaultLimits().MaxOutput,
			},
			Now: date.Now,
		},
		Sweeper: Sweeper{
			After:       duration("ITEM_SWEEP_AFTER", 15*time.Minute),
			EnrichAfter: duration("ITEM_ENRICH_SWEEP_AFTER", 6*time.Hour),
			Limit:       1000,
		},
		Accounts: Accounts{
			RegistrationOpen: env.Bool("REGISTRATION_OPEN", true),
		},
		Social: Social{
			EmailKey:                emailKey(env, app.Config().App),
			InvitesOpenRegistration: env.Bool("INVITES_OPEN_REGISTRATION", true),
			InviteLifetime:          domain.RetainInvites,
			RequestsPerDay:          env.Int("FRIEND_REQUESTS_PER_DAY", 30),
			RecommendationsPerDay:   env.Int("RECOMMENDATIONS_PER_DAY", 50),
			EmailInvitesPerDay:      env.Int("EMAIL_INVITES_PER_DAY", 10),
			CommentsPerMinute:       10,
			CommentsPerDay:          env.Int("COMMENTS_PER_DAY", 200),
			InvitesPerAddress:       3,
		},
		Billing:       newBilling(env, app.Config().App),
		Legal:         newLegal(env),
		Exports:       Exports{Disk: exportsDisk(env, app.Config().Filesystems.Disks)},
		PreviewMailer: mailers.PreviewMailer(env, app.Config().Mail.Mailer),
		MailHooks:     newMailHooks(env),
		Backups:       newBackups(env, app.Config().Filesystems.Disks),
		Metrics:       newMetrics(env),
		Tracking:      newTracking(env, app.Config().App),
		Stream: Stream{
			Window:        time.Duration(env.Int("STREAM_WINDOW_DAYS", 3)) * 24 * time.Hour,
			TasteModel:    tasteModel(models.Config),
			SimulationTTL: duration("STREAM_SIMULATION_TTL", 2*time.Minute),
		},
	}
}

// rawConnection runs fn on a pgx connection of the pool, outside any
// transaction (a query inside one, a test's too, must use its connection).
// Queries on it skip the framework's query log.
func rawConnection(ctx context.Context, fn func(conn *pgx.Conn) error) error {
	d := db.From(ctx)
	if d.InTransaction() || d.Pool() == nil {
		return store.ErrNoRaw
	}
	conn, err := d.Pool().Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	return conn.Raw(func(driverConn any) error {
		// The framework's driver wraps stdlib.Conn and keeps its Conn method.
		c, ok := driverConn.(interface{ Conn() *pgx.Conn })
		if !ok {
			return store.ErrNoRaw
		}

		return fn(c.Conn())
	})
}

// PublicAppKeys are the APP_KEYs written in this repository (the
// production example, tests, an earlier CI job): anyone can read them, so
// production refuses them. A test finds every APP_KEY in the repository
// and fails until it is listed here.
var PublicAppKeys = []string{
	"base64:bm90LWEtcmVhbC1rZXktLXJlcGxhY2UtaXQtbm93ISE=",
	"base64:Y2ktb25seS1ub3QtYS1zZWNyZXQtYXBwLWtleS0wMDA=",
	"base64:c2FtZS1rZXktZm9yLWJvdGgtb2YtdGhlbS4uLi4uLi4=",
}

// The shortest keys production accepts, in bytes (APP_KEY decoded).
const (
	AppKeyBytes      = 32
	MinEmailKeyBytes = 32
	MinMetricsToken  = 24
)

// Placeholder marks a value of deploy/env.production.example that the
// operator must replace.
const Placeholder = "REPLACE"

// CheckKeys refuses EMAIL_HMAC_KEY when it is APP_KEY, as written or
// decoded: the opt-out list is kept under it, so it must outlive a
// rotation of APP_KEY. In production it also refuses a placeholder from
// the example, an APP_KEY published in this repository or not of
// AppKeyBytes, an EMAIL_HMAC_KEY shorter than MinEmailKeyBytes and a
// METRICS_TOKEN shorter than MinMetricsToken. No error quotes a key.
func CheckKeys(env *config.Env, app config.App) error {
	email := env.String("EMAIL_HMAC_KEY", "")
	if email != "" && app.Key != "" && sameKey(email, app.Key) {
		return errors.New("config: EMAIL_HMAC_KEY is APP_KEY; it needs a key of its own, since rotating APP_KEY would make the opt-out list unreadable")
	}
	if app.Env != config.Production {
		return nil
	}
	var errs []error
	if key := app.Key; key != "" {
		switch {
		case strings.Contains(key, Placeholder) || slices.Contains(PublicAppKeys, key):
			errs = append(errs, errors.New("config: APP_KEY is a key published in the NewsGeister repository; make one of your own (`web key:generate --show`)"))
		case len(KeyBytes(key)) != AppKeyBytes:
			errs = append(errs, fmt.Errorf("config: APP_KEY is %d bytes; it needs %d (`web key:generate --show`)", len(KeyBytes(key)), AppKeyBytes))
		}
	}
	switch {
	case email == "":
	case strings.Contains(email, Placeholder):
		errs = append(errs, errors.New("config: EMAIL_HMAC_KEY is the example's placeholder; make one with `openssl rand -base64 32`"))
	case len(email) < MinEmailKeyBytes:
		errs = append(errs, fmt.Errorf("config: EMAIL_HMAC_KEY is %d bytes; it needs at least %d (`openssl rand -base64 32`)", len(email), MinEmailKeyBytes))
	}
	switch token := env.String("METRICS_TOKEN", ""); {
	case token == "":
	case strings.Contains(token, Placeholder):
		errs = append(errs, errors.New("config: METRICS_TOKEN is the example's placeholder; make one with `openssl rand -hex 24`"))
	case len(token) < MinMetricsToken:
		errs = append(errs, fmt.Errorf("config: METRICS_TOKEN is %d characters; it needs at least %d (`openssl rand -hex 24`)", len(token), MinMetricsToken))
	}

	return errors.Join(errs...)
}

// KeyBytes is a key as the app uses it: decoded after a base64: prefix,
// as it is otherwise.
func KeyBytes(key string) []byte {
	if encoded, ok := strings.CutPrefix(key, "base64:"); ok {
		if b, err := base64.StdEncoding.DecodeString(encoded); err == nil {
			return b
		}
	}

	return []byte(key)
}

// sameKey reports whether the email key is the app key: as written, or
// the same bytes once either is decoded.
func sameKey(email, app string) bool {
	return email == app || bytes.Equal(KeyBytes(email), KeyBytes(app)) || bytes.Equal([]byte(email), KeyBytes(app))
}

// emailKey reads EMAIL_HMAC_KEY: required in production; elsewhere a key
// derived from APP_KEY stands in. It must not be APP_KEY itself, so that
// rotating APP_KEY leaves the opt-out list readable (CheckKeys).
// CheckQueue refuses the sync queue in production: invite deliveries would
// run inside the sender's request, and how long it takes would tell the
// sender whether an address has an account.
func CheckQueue(cfg *config.Config) error {
	if cfg.App.Env != config.Production {
		return nil
	}
	if c, ok := cfg.Queue.Connections[cfg.Queue.Default]; cfg.Queue.Default == "sync" || (ok && c.Driver == "sync") {
		return errors.New("config: QUEUE_CONNECTION is sync; production needs a real queue, since invite emails must not be sent inside the sender's request")
	}

	return nil
}

func emailKey(env *config.Env, app config.App) []byte {
	key := env.String("EMAIL_HMAC_KEY", "")
	if key == "" {
		if app.Env == config.Production {
			env.Require("EMAIL_HMAC_KEY")
		}
		mac := hmac.New(sha256.New, []byte(app.Key))
		mac.Write([]byte("newsgeister email hmac, development only"))

		return mac.Sum(nil)
	}
	return []byte(key)
}

func tasteModel(cfg ai.Config) string {
	model := cfg.TasteModel()
	if model == "" {
		slog.Warn("Taste similarity is off: the embedding model isn't listed as keeping its meaning in its first 256 dimensions (nested_256_models).",
			"model", cfg.Tasks[ai.TaskEmbedding].Model)
	}

	return model
}

func parseProxy(value string) (*url.URL, error) {
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("isn't an http(s) proxy URL")
	}

	return u, nil
}

// rawHTMLDisk reads RAW_HTML_DISK and stops the app at startup when the disk
// doesn't exist, rather than failing every item later. The default disk, s3,
// exists only when AWS_BUCKET is set.
func rawHTMLDisk(env *config.Env, disks map[string]config.Disk) string {
	disk := env.Value("RAW_HTML_DISK", "s3", func(name string) (string, error) {
		if _, ok := disks[name]; !ok {
			return "", errors.New("names no storage disk (s3 exists only when AWS_BUCKET is set)")
		}
		return name, nil
	})
	if _, ok := disks[disk]; !ok {
		env.Require("AWS_BUCKET")
	}

	return disk
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
