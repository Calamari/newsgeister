package domain

import "time"

// How long each kind of data is kept. Each period is written here once;
// the jobs that delete the data and the privacy policy both read it from
// here (resources/legal/*/privacy.md quotes them through legal.Retention),
// so the policy can't say one thing while the code does another.
const (
	Day = 24 * time.Hour

	// RetainAgentConversations: a conversation with the agent, after its
	// last message.
	RetainAgentConversations = 30 * Day
	// RetainInvites: an invite that wasn't used (its token and the
	// address's keyed hash), from when it was made.
	RetainInvites = 30 * Day
	// RetainLimitUses: the uses of a daily limit count for a day.
	RetainLimitUses = Day
	// RetainExports: a data export, from when it was ready.
	RetainExports = 7 * Day
	// ExportEvery: one data export per person in this time.
	ExportEvery = Day
	// RetainPasswordResets: a password reset token.
	RetainPasswordResets = time.Hour
	// RetainDigestSends: the record of a morning digest (and the email
	// while it is being sent).
	RetainDigestSends = 90 * Day
	// RetainDigestLinkHits: the recent hits of the digest's story links.
	RetainDigestLinkHits = Day
	// RetainRawHTML is the default of RAW_HTML_RETENTION_DAYS: the raw
	// HTML of a fetched article page.
	RetainRawHTML = 30 * Day
	// RetainItemImages: the small copies of an article's picture the
	// stream shows (ADR 0009), from when they were made.
	RetainItemImages = 30 * Day
	// RetainBillingEvents: Mollie's webhook calls.
	RetainBillingEvents = 30 * Day
	// RetainFailedJobs: a job that failed for good (its payload can name a
	// person by id).
	RetainFailedJobs = 30 * Day
	// RetainScheduleRuns: the last run of a scheduled task that no longer
	// runs.
	RetainScheduleRuns = 30 * Day
	// RetainEvalFlagReaders: who flagged a score as wrong; the flag stays
	// without them.
	RetainEvalFlagReaders = 30 * Day
	// RetainGoneAddresses: after an account's deletion was asked for, a
	// keyed hash of its address keeps mail that was already queued for it
	// from going out (the confirmation of the deletion goes all the same).
	RetainGoneAddresses = 30 * Day
	// RetainClosedBillingCustomers: a deleted account's Mollie customer
	// without receipts (nothing was paid for), with its payments and
	// subscriptions, from when it was closed. The hourly check goes
	// through a closed customer for 30 days (a checkout left open may
	// still be paid and is refunded), so this is longer.
	RetainClosedBillingCustomers = 60 * Day
	// RetryDeletionsAfter: an account deletion that hasn't happened this
	// long after it was asked for is queued again, every hour.
	RetryDeletionsAfter = time.Hour
	// RetainDeletedHandles: a deleted account's handle can't be taken.
	RetainDeletedHandles = HandleReservedFor
	// RetainReports: a report, after the last decision on it (an
	// objection is possible for 6 months, Art. 20 (1) DSA).
	RetainReports = 365 * Day
	// RetainLogs is what the deployment keeps of the server logs
	// (deploy/compose.yml rotates them); the app writes no log files of
	// its own.
	RetainLogs = 14 * Day
	// RetainBackups: the oldest database backup the rotation keeps (7
	// daily, 4 weekly, 6 monthly: a monthly one stays for 6 months after
	// the month it was taken in). A deleted account is gone from every
	// backup after this. internal/backup.Keep.Longest must not exceed it.
	RetainBackups = 7 * 31 * Day
	// RetainMailWebhooks: the ids of the mail provider's bounce and
	// complaint calls, kept to refuse a call that comes twice.
	RetainMailWebhooks = 7 * Day
	// RetainReceiptYears: receipts (invoices) are kept for 8 years after
	// the end of the calendar year they were issued in: § 147 (1) no. 4,
	// (3) and (4) AO, § 14b (1) UStG and § 257 (4) HGB, each as amended by
	// the Viertes Bürokratieentlastungsgesetz (BEG IV) from 1 January 2025
	// (10 years before). A tax adviser should confirm it.
	RetainReceiptYears = 8
)

// ReceiptRetainedUntil is when a receipt issued at issued may be deleted:
// the end of its calendar year plus RetainReceiptYears.
func ReceiptRetainedUntil(issued time.Time) time.Time {
	return time.Date(issued.UTC().Year()+RetainReceiptYears+1, time.January, 1, 0, 0, 0, 0, time.UTC)
}

// ExcerptLength is the most characters of a source's own text the app ever
// shows of a stored article (stream cards, digest, recommendations, public
// pages, the agent's answers): the title, our own summary, this excerpt and
// the link. ADR 0009 says what it is based on.
const ExcerptLength = 200
