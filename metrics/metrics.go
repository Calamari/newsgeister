// Package metrics holds the process's Prometheus metrics. Each process
// counts its own (requests in web, emails in the workers); the web process
// also reads the database's state at each scrape (monitoring.Database).
// Labels have few values: route groups, queues, kinds. Never an ID, a
// handle, an address or a URL.
package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
)

// Registry is the process's registry, served on METRICS_ADDR.
var Registry = prometheus.NewRegistry()

var (
	// HTTPRequests counts requests by route group, method and status
	// class (2xx, 3xx, 4xx, 5xx).
	HTTPRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "newsgeister_http_requests_total",
		Help: "HTTP requests by route group, method and status class.",
	}, []string{"group", "method", "status"})

	// HTTPDuration is the time to the response, by route group.
	HTTPDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "newsgeister_http_request_duration_seconds",
		Help:    "Time to answer an HTTP request, by route group.",
		Buckets: []float64{.005, .01, .025, .05, .1, .15, .25, .5, 1, 2.5, 5},
	}, []string{"group"})

	// MailSent counts emails by kind (digest, invite, account) and what
	// became of them: sent (the provider took it), held (a bounce, a
	// complaint or a deleted account) or failed.
	MailSent = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "newsgeister_mail_total",
		Help: "Emails by kind and result (sent, held, failed).",
	}, []string{"kind", "result"})

	// MailEvents counts the bounces and complaints the providers' webhooks
	// reported.
	MailEvents = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "newsgeister_mail_webhook_events_total",
		Help: "Bounces and complaints reported by the mail providers' webhooks.",
	}, []string{"provider", "kind"})
)

func init() {
	Registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		HTTPRequests, HTTPDuration, MailSent, MailEvents,
	)
}
