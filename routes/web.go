package routes

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/admin"
	"app/handlers/adminbounces"
	"app/handlers/admincosts"
	"app/handlers/admineval"
	"app/handlers/adminevalentries"
	"app/handlers/adminevalitems"
	"app/handlers/adminevalruns"
	"app/handlers/adminexpanderactivations"
	"app/handlers/adminexpanderdrafts"
	"app/handlers/adminexpanderdryruns"
	"app/handlers/adminexpanderruns"
	"app/handlers/adminexpanders"
	"app/handlers/adminexpanderversions"
	"app/handlers/adminfailedjobs"
	"app/handlers/adminitemruns"
	"app/handlers/adminjobretries"
	"app/handlers/adminjobs"
	"app/handlers/adminlabelmerges"
	"app/handlers/adminlabels"
	"app/handlers/adminlabeltexts"
	"app/handlers/adminoverview"
	"app/handlers/adminpeople"
	"app/handlers/adminqueueretries"
	"app/handlers/adminreports"
	"app/handlers/adminsourcefetches"
	"app/handlers/adminsourceitemruns"
	"app/handlers/adminsources"
	"app/handlers/agent"
	"app/handlers/agentapplications"
	"app/handlers/agentmessages"
	"app/handlers/billingintervals"
	"app/handlers/blocks"
	"app/handlers/cancellations"
	"app/handlers/checkouts"
	"app/handlers/comments"
	"app/handlers/contacts"
	"app/handlers/deletions"
	"app/handlers/devcomponents"
	"app/handlers/devmail"
	"app/handlers/digestlinks"
	"app/handlers/digestoffers"
	"app/handlers/digestunsubscribes"
	"app/handlers/emailbounces"
	"app/handlers/emailchanges"
	"app/handlers/emailverifications"
	"app/handlers/events"
	"app/handlers/exports"
	"app/handlers/friendrequests"
	"app/handlers/friends"
	"app/handlers/friendsearch"
	"app/handlers/handles"
	"app/handlers/inviteacceptances"
	"app/handlers/invitelinks"
	"app/handlers/invites"
	"app/handlers/itemopens"
	"app/handlers/legalpages"
	"app/handlers/locales"
	"app/handlers/notices"
	"app/handlers/objections"
	"app/handlers/offline"
	"app/handlers/optouts"
	"app/handlers/passwordlinks"
	"app/handlers/passwordresets"
	"app/handlers/paymentmethods"
	"app/handlers/recommendationpages"
	"app/handlers/recommendations"
	"app/handlers/registrations"
	"app/handlers/reports"
	"app/handlers/rules"
	"app/handlers/saved"
	"app/handlers/saves"
	"app/handlers/serviceworker"
	"app/handlers/sessions"
	"app/handlers/settings"
	"app/handlers/socialconfirmations"
	"app/handlers/sociallogin"
	"app/handlers/socialsignups"
	"app/handlers/sourcecatalogue"
	"app/handlers/sourcediscoveries"
	"app/handlers/sources"
	"app/handlers/stats"
	"app/handlers/stream"
	"app/handlers/subscriptions"
	"app/handlers/termsacceptances"
	"app/handlers/verifiedemails"
	"app/handlers/votes"
	"app/handlers/webmanifest"
	"app/handlers/welcome"
	"app/internal/legal"
	"app/limits"
	"app/social"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", welcome.Show).Name("welcome")
	// The installable app (docs/how-to/pwa.md): its manifest, its service
	// worker and the Offline page that worker shows.
	route.Get("/manifest.webmanifest", webmanifest.Show).Name("webmanifest")
	route.Get("/sw.js", serviceworker.Show).Name("serviceworker")
	route.Get("/offline", offline.Show).Name("offline")
	// The legal pages and the language switch, signed in or out.
	for _, page := range legal.Pages {
		route.Get("/"+page, legalpages.Show).Name("legal." + page)
	}
	// The contact form, linked from the Impressum: it mails LEGAL_EMAIL.
	route.Get("/contact", contacts.Show).Name("contact.show").
		Middleware(middleware.ThrottlePerMinute(60).WithBucket("contact-form"))
	route.Post("/contact", contacts.Store).Name("contact.store").
		Middleware(middleware.ThrottlePerMinute(5).WithBucket("contact"))
	route.Post("/locale", locales.Store).Name("locale.store").
		Middleware(middleware.ThrottlePerMinute(30).WithBucket("locale"))
	route.Get("/handles/{handle}", handles.Show).
		Middleware(middleware.ThrottlePerMinute(60).WithBucket("handles")).Name("handles.show")
	// Signed in or not: a signed-in person may come back from their provider
	// to confirm an email change, and the "check your email" page and its
	// email change link work before anyone is signed in, as does the
	// verification link a new person opens.
	route.Get("/auth/{provider}/callback", sociallogin.Callback).
		Middleware(middleware.ThrottlePerMinute(20).WithBucket("social-callback")).Name("social.callback")
	route.Get("/email/verify", emailverifications.Show).Name("verification.notice")
	route.Get("/email/verify/{id}/{hash}", verifiedemails.Show).
		Middleware(middleware.ThrottlePerMinute(6).WithBucket("verification-verify")).Name("verification.verify")
	route.Post("/email/verification-notification", emailverifications.Store).
		Middleware(middleware.ThrottlePerMinute(6).WithLimits(limits.VerificationLinksPerDay).WithBucket("verification-resend")).Name("verification.send")
	route.Get("/settings/email/{user}/{hash}", emailchanges.Show).
		Middleware(middleware.ValidateSignature{}, middleware.ThrottlePerMinute(6).WithBucket("email-changes")).
		Name("email-changes.show")

	// The notice form (Art. 16 DSA) and the objection to a decision (Art.
	// 20), signed in or out; the objection link is signed per report and
	// party (docs/how-to/moderation.md).
	route.Get("/reports/new", notices.Create).Name("reports.create").
		Middleware(middleware.ThrottlePerMinute(60).WithBucket("report-form"))
	route.Get("/reports/{report}/objection/{party}", objections.Show).Name("reports.objection.show").
		Middleware(middleware.ValidateSignature{}, middleware.ThrottlePerMinute(30).WithBucket("objections"))
	route.Post("/reports/{report}/objection/{party}", objections.Store).Name("reports.objection.store").
		Middleware(middleware.ValidateSignature{}, middleware.ThrottlePerMinute(5).WithBucket("objections"))

	// Social pages that work signed in or out. Every social route goes
	// through social.Checked, which refuses an answer that didn't ask
	// internal/policy (tests/feature/social_routes_test.go).
	route.Middleware(social.Checked{}).Group(func(route *routing.Router) {
		route.Post("/reports", reports.Store).Name("reports.store").
			Middleware(middleware.ThrottlePerMinute(10).WithBucket("reports"))
		route.Get("/invites/{token}", invites.Show).Name("invites.show").
			Middleware(middleware.ThrottlePerMinute(30).WithBucket("invites"))
	})
	// Opting out of invite emails reads nothing of anyone: the signed code
	// names the address. The POST is what RFC 8058 one-click sends from a
	// mail client, without a CSRF token.
	route.Get("/opt-out/{code}", optouts.Show).Name("opt-outs.show").
		Middleware(middleware.ThrottlePerMinute(30).WithBucket("opt-outs"))
	route.Post("/opt-out/{code}", optouts.Store).Name("opt-outs.store").
		Without(middleware.ValidateCSRFToken{}).
		Middleware(middleware.ThrottlePerMinute(30).WithBucket("opt-outs"))

	// The digest's links work signed in or out: a story link is
	// signed for one person and story and records their open; the
	// unsubscribe code is signed per person. The unsubscribe POST is RFC
	// 8058 one-click from a mail client, without a CSRF token.
	//
	// A story link always redirects: over its limit (120 a minute per
	// client, in the handler) it only stops recording. The unsubscribe is
	// limited per code in the handler (10 a minute), since one-click POSTs
	// of many people come from a mail provider's few servers; the limit
	// per client here is only against floods.
	route.Get("/d/{token}", digestlinks.Show).Name("digest.links.show")
	route.Get("/digest/unsubscribe/{code}", digestunsubscribes.Show).Name("digest.unsubscribes.show").
		Middleware(middleware.ThrottlePerMinute(600).WithBucket("digest-unsubscribes"))
	route.Post("/digest/unsubscribe/{code}", digestunsubscribes.Store).Name("digest.unsubscribes.store").
		Without(middleware.ValidateCSRFToken{}).
		Middleware(middleware.ThrottlePerMinute(600).WithBucket("digest-unsubscribes"))

	route.Middleware(auth.RedirectIfAuthenticated{}).Group(func(route *routing.Router) {
		route.Get("/login", sessions.Create).Name("login")
		route.Post("/login", sessions.Store).Middleware(middleware.ThrottlePerMinute(20).WithBucket("login"))
		route.Get("/register", registrations.Create).Name("register")
		route.Post("/register", registrations.Store).Middleware(middleware.ThrottlePerMinute(5).WithLimits(limits.RegistrationsPerIPDay).WithBucket("register"))
		route.Get("/forgot-password", passwordlinks.Create).Name("password.request")
		route.Post("/forgot-password", passwordlinks.Store).
			Middleware(middleware.ThrottlePerMinute(5).WithLimits(limits.PasswordLinksPerIPDay).WithBucket("password-links"))
		route.Get("/reset-password/{token}", passwordresets.Create).Name("password.reset")
		route.Post("/reset-password", passwordresets.Store).
			Middleware(middleware.ThrottlePerMinute(10).WithBucket("password-resets"))

		route.Get("/auth/{provider}/redirect", sociallogin.Redirect).Name("social.redirect")
		route.Get("/signup/handle", socialsignups.Create).Name("social-signup.create")
		route.Post("/signup/handle", socialsignups.Store).Middleware(middleware.ThrottlePerMinute(10).WithBucket("social-signup"))
	})

	route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Post("/logout", sessions.Destroy).Name("logout")
		route.Post("/terms/acceptance", termsacceptances.Store).Name("terms.acceptance.store").
			Middleware(middleware.ThrottlePerMinute(10).WithBucket("terms"))

		// Settings stay open before the email is verified, so a mistyped
		// address can be corrected.
		route.Get("/settings", settings.Show).Name("settings.show")
		route.Put("/settings", settings.Update).Name("settings.update").
			Middleware(middleware.ThrottlePerMinute(10).WithBucket("settings"))
		route.Post("/settings/email", emailchanges.Store).Name("email-changes.store").
			Middleware(middleware.ThrottlePerMinute(5).WithLimits(limits.EmailChangesPerDay).WithBucket("email-change-requests"))
		route.Get("/settings/email/confirmation", socialconfirmations.Create).Name("social-confirmations.create")
		route.Delete("/settings/email/bounce", emailbounces.Destroy).Name("email-bounces.destroy").
			Middleware(middleware.ThrottlePerMinute(3).WithBucket("email-bounces"))

		// "Download my data" and "Delete my account" (docs/how-to/accounts.md).
		route.Post("/settings/exports", exports.Store).Name("exports.store").
			Middleware(middleware.ThrottlePerMinute(5).WithBucket("exports"))
		route.Get("/exports/{export}", exports.Show).Name("exports.show").
			Middleware(middleware.ValidateSignature{}, middleware.ThrottlePerMinute(30).WithBucket("export-downloads"))
		route.Post("/settings/deletion", deletions.Store).Name("deletions.store").
			Middleware(middleware.ThrottlePerMinute(5).WithBucket("deletions"))
		route.Get("/settings/deletion/{user}/confirmation", deletions.Confirm).Name("deletions.confirmation").
			Middleware(middleware.ValidateSignature{}, middleware.ThrottlePerMinute(10).WithBucket("deletions"))
		route.Post("/settings/deletion/{user}/confirmation", deletions.Destroy).Name("deletions.destroy").
			Middleware(middleware.ValidateSignature{}, middleware.ThrottlePerMinute(5).WithBucket("deletions"))

		route.Middleware(auth.RequireVerifiedEmail{}).Group(func(route *routing.Router) {
			route.Get("/stream", stream.Index).Name("home")
			route.Post("/digest/offer", digestoffers.Store).Name("digest.offer.store").
				Middleware(middleware.ThrottlePerMinute(10).WithBucket("digest-offer"))
			route.Get("/saved", saved.Index).Name("saved.index")
			route.Get("/items/{item}/open", itemopens.Show).Name("items.open")
			route.Put("/items/{item}/vote", votes.Update).Name("items.vote.update").
				Middleware(middleware.ThrottlePerMinute(120).WithBucket("votes"))
			route.Put("/items/{item}/save", saves.Update).Name("items.save.update")
			route.Delete("/items/{item}/save", saves.Destroy).Name("items.save.destroy")
			route.Post("/events", events.Store).Name("events.store").
				Middleware(middleware.ThrottlePerMinute(60).WithBucket("events"))

			route.Get("/sources", sources.Index).Name("sources.index")
			route.Get("/sources/add", sourcediscoveries.Create).Name("sources.add")
			route.Get("/sources/catalogue", sourcecatalogue.Index).Name("sources.catalogue")
			route.Post("/sources/discoveries", sourcediscoveries.Store).Name("sources.discoveries.store")
			route.Post("/subscriptions", subscriptions.Store).Name("subscriptions.store")
			route.Patch("/subscriptions/{source}", subscriptions.Update).Name("subscriptions.update")
			route.Delete("/subscriptions/{source}", subscriptions.Destroy).Name("subscriptions.destroy")

			route.Middleware(social.Checked{}).Group(func(route *routing.Router) {
				route.Get("/friends", friends.Index).Name("friends")
				route.Delete("/friends/{handle}", friends.Destroy).Name("friends.destroy")
				route.Get("/friends/search", friendsearch.Index).Name("friends.search").
					Middleware(middleware.ThrottlePerMinute(60).WithBucket("friend-search"))
				route.Post("/friend-requests", friendrequests.Store).Name("friend-requests.store").
					Middleware(middleware.ThrottlePerMinute(20).WithBucket("friend-requests"))
				route.Put("/friend-requests/{handle}", friendrequests.Update).Name("friend-requests.update").
					Middleware(middleware.ThrottlePerMinute(60).WithBucket("friend-answers"))
				route.Delete("/friend-requests/{handle}", friendrequests.Destroy).Name("friend-requests.destroy").
					Middleware(middleware.ThrottlePerMinute(60).WithBucket("friend-answers"))
				route.Post("/blocks", blocks.Store).Name("blocks.store").
					Middleware(middleware.ThrottlePerMinute(20).WithBucket("blocks"))
				route.Delete("/blocks/{handle}", blocks.Destroy).Name("blocks.destroy").
					Middleware(middleware.ThrottlePerMinute(20).WithBucket("blocks"))

				route.Get("/items/{item}/recommendation", recommendations.Create).Name("recommendations.create").
					Middleware(middleware.ThrottlePerMinute(60).WithBucket("recommend-dialog"))
				route.Post("/recommendations", recommendations.Store).Name("recommendations.store").
					Middleware(middleware.ThrottlePerMinute(10).WithBucket("recommendations"))
				route.Post("/recommendations/{recommendation}/comments", comments.Store).Name("comments.store")
				route.Delete("/comments/{comment}", comments.Destroy).Name("comments.destroy").
					Middleware(middleware.ThrottlePerMinute(30).WithBucket("comment-deletes"))

				route.Post("/invite-links", invitelinks.Store).Name("invite-links.store").
					Middleware(middleware.ThrottlePerMinute(10).WithBucket("invite-links"))
				route.Delete("/invite-links/{invite}", invitelinks.Destroy).Name("invite-links.destroy").
					Middleware(middleware.ThrottlePerMinute(30).WithBucket("invite-links"))
				route.Post("/invites/{token}/acceptance", inviteacceptances.Store).Name("invites.acceptance.store").
					Middleware(middleware.ThrottlePerMinute(10).WithBucket("invite-acceptances"))
			})
			route.Get("/stats", stats.Index).Name("stats")

			// Billing: the plan is never taken from the browser; these only
			// send the person to Mollie's checkout or change their own
			// subscription there, and the payments set the plan.
			route.Post("/billing/checkout", checkouts.Store).Name("billing.checkout.store").
				Middleware(middleware.ThrottlePerMinute(10).WithBucket("billing"))
			route.Post("/billing/payment-method", paymentmethods.Store).Name("billing.payment-method.store").
				Middleware(middleware.ThrottlePerMinute(10).WithBucket("billing"))
			route.Put("/billing/interval", billingintervals.Update).Name("billing.interval.update").
				Middleware(middleware.ThrottlePerMinute(10).WithBucket("billing"))
			route.Get("/billing/cancel", cancellations.Create).Name("billing.cancellation.create")
			route.Post("/billing/cancel", cancellations.Store).Name("billing.cancellation.store").
				Middleware(middleware.ThrottlePerMinute(10).WithBucket("billing"))
			route.Delete("/billing/cancel", cancellations.Destroy).Name("billing.cancellation.destroy").
				Middleware(middleware.ThrottlePerMinute(10).WithBucket("billing"))

			route.Get("/agent", agent.Index).Name("agent")
			route.Post("/agent/messages", agentmessages.Store).Name("agent.messages.store").
				Middleware(middleware.ThrottlePerMinute(20).WithBucket("agent-messages"))
			route.Post("/agent/applications", agentapplications.Store).Name("agent.applications.store").
				Middleware(middleware.ThrottlePerMinute(30).WithBucket("agent-applications"))
			route.Get("/rules", rules.Index).Name("rules.index")
			route.Patch("/rules/{rule}", rules.Update).Name("rules.update").
				Middleware(middleware.ThrottlePerMinute(60).WithBucket("rules"))
			route.Delete("/rules/{rule}", rules.Destroy).Name("rules.destroy").
				Middleware(middleware.ThrottlePerMinute(60).WithBucket("rules"))

		})

		route.Prefix("/admin").Name("admin.").Middleware(admin.Admins{}).Group(func(route *routing.Router) {
			route.Get("", adminoverview.Index).Name("overview")
			route.Get("/sources", adminsources.Index).Name("sources.index")
			// Bulk actions on the sources ticked in the list.
			sourceActions := middleware.ThrottlePerMinute(30).WithBucket("admin-source-actions")
			route.Delete("/sources", adminsources.Destroy).Name("sources.destroy").Middleware(sourceActions)
			route.Post("/sources/item-runs", adminsourceitemruns.Store).Name("sources.item-runs.store").Middleware(sourceActions)
			route.Get("/sources/{source}", adminsources.Show).Name("sources.show")
			route.Patch("/sources/{source}", adminsources.Update).Name("sources.update").
				Middleware(middleware.ThrottlePerMinute(30).WithBucket("admin-sources"))
			route.Post("/sources/{source}/fetches", adminsourcefetches.Store).Name("sources.fetches.store")
			// Expanders turn digest entries into their linked articles (ADR
			// 0012); every change is logged with the admin's handle.
			expanderActions := middleware.ThrottlePerMinute(30).WithBucket("admin-expanders")
			route.Get("/expanders", adminexpanders.Index).Name("expanders.index")
			route.Post("/expanders", adminexpanders.Store).Name("expanders.store").Middleware(expanderActions)
			route.Get("/expanders/{expander}", adminexpanders.Show).Name("expanders.show")
			route.Patch("/expanders/{expander}", adminexpanders.Update).Name("expanders.update").Middleware(expanderActions)
			route.Delete("/expanders/{expander}", adminexpanders.Destroy).Name("expanders.destroy").Middleware(expanderActions)
			route.Post("/expanders/{expander}/versions", adminexpanderversions.Store).Name("expanders.versions.store").Middleware(expanderActions)
			route.Post("/expanders/{expander}/versions/{version}/activation", adminexpanderactivations.Store).
				Name("expanders.versions.activation.store").Middleware(expanderActions)
			route.Post("/expanders/{expander}/dry-runs", adminexpanderdryruns.Store).Name("expanders.dry-runs.store").Middleware(expanderActions)
			route.Post("/expanders/{expander}/runs", adminexpanderruns.Store).Name("expanders.runs.store").Middleware(expanderActions)
			route.Post("/expanders/{expander}/drafts", adminexpanderdrafts.Store).Name("expanders.drafts.store").Middleware(expanderActions)
			// "Run again" on a failed item: throttled, and logged with the
			// admin's handle.
			route.Post("/items/{item}/runs", adminitemruns.Store).Name("items.runs.store").
				Middleware(middleware.ThrottlePerMinute(30).WithBucket("admin-item-runs"))

			route.Get("/eval", admineval.Index).Name("eval.index")
			route.Get("/eval/items/{item}", adminevalitems.Show).Name("eval.items.show")
			route.Get("/eval/entries", adminevalentries.Index).Name("eval.entries.index")
			route.Post("/eval/entries", adminevalentries.Store).Name("eval.entries.store")
			route.Get("/eval/entries/{entry}/edit", adminevalentries.Edit).Name("eval.entries.edit")
			route.Put("/eval/entries/{entry}", adminevalentries.Update).Name("eval.entries.update")
			route.Delete("/eval/entries/{entry}", adminevalentries.Destroy).Name("eval.entries.destroy")
			route.Get("/eval/runs", adminevalruns.Index).Name("eval.runs.index")
			route.Get("/costs", admincosts.Index).Name("costs.index")
			route.Get("/labels", adminlabels.Index).Name("labels.index")
			route.Get("/labels/{label}", adminlabels.Show).Name("labels.show")
			route.Patch("/labels/{label}", adminlabels.Update).Name("labels.update")
			route.Post("/labels/{label}/merges", adminlabelmerges.Store).Name("labels.merges.store")
			route.Put("/labels/{label}/texts/{language}", adminlabeltexts.Update).Name("labels.texts.update")
			route.Delete("/labels/{label}/texts/{language}", adminlabeltexts.Destroy).Name("labels.texts.destroy")
			route.Get("/reports", adminreports.Index).Name("reports.index")
			route.Patch("/reports/{report}", adminreports.Update).Name("reports.update")
			route.Patch("/reports/{report}/objection", adminreports.UpdateObjection).Name("reports.objection.update")
			route.Get("/people", adminpeople.Index).Name("people.index")
			route.Delete("/people/{user}/bounce", adminbounces.Destroy).Name("people.bounce.destroy")

			// The jobs panel's actions change what workers run: throttled,
			// and logged with the admin's handle.
			jobActions := middleware.ThrottlePerMinute(30).WithBucket("admin-jobs")
			route.Get("/jobs", adminjobs.Index).Name("jobs.index")
			route.Post("/jobs/failed/{job}/retries", adminjobretries.Store).Name("jobs.failed.retries.store").Middleware(jobActions)
			route.Delete("/jobs/failed/{job}", adminfailedjobs.Destroy).Name("jobs.failed.destroy").Middleware(jobActions)
			route.Post("/jobs/queues/{queue}/retries", adminqueueretries.Store).Name("jobs.queues.retries.store").Middleware(jobActions)
		})
	})

	if cfg.App.Env == config.Local {
		route.Get("/dev/components", devcomponents.Index).Name("dev.components.index")
		route.Get("/dev/mosaic", devcomponents.Mosaic).Name("dev.mosaic")
		route.Get("/dev/mail/digest", devmail.Digest).Name("dev.mail.digest").
			Middleware(auth.Authenticate{}, auth.RequireVerifiedEmail{})
	}

	// /@handle/recommends lives here: a route parameter fills a whole
	// segment, so the "@" can't be in the pattern, and "/{handle}/recommends"
	// would clash with every "/x/{y}" route. The fallback runs after the
	// routes and public/, with the web middleware; the page adds its own.
	publicPage := middleware.ThrottlePerMinute(120).WithBucket("recommendation-pages")
	route.Fallback(func(r *web.Request) *web.Response {
		if _, ok := recommendationpages.Handle(r.URL.Path); ok {
			return publicPage.Handle(r, func(r *web.Request) *web.Response {
				return social.Checked{}.Handle(r, recommendationpages.Show)
			})
		}

		return web.Abort(http.StatusNotFound)
	})
}
