{{/*
DRAFT for a lawyer's review (phase 8a). Not legal advice. Points to check:
the legal basis named for each purpose; the transfer basis for Anthropic
(the EU-US Data Privacy Framework, Art. 45 GDPR, if Anthropic is certified
under it, with the standard contractual clauses of its DPA as the
fallback: check the current certification and DPA); the statement that no
data protection officer is needed (§ 38 BDSG: fewer than 20 people
regularly processing personal data, and no core activity that would need
one under Art. 37 GDPR); the retention periods (they come from
internal/domain/retention.go, so change them there); the receipts' period
(8 years since BEG IV) and whether a receipt may be kept without the
buyer's email address (a question for the tax adviser,
docs/how-to/legal.md); the contact form; and the cookie section (§ 25
TDDDG).
*/ -}}
# Privacy policy

This policy explains which personal data {{.AppName}} processes, why, on which legal basis, who receives it and how long it is kept (Art. 13 GDPR).

## Who is responsible

{{.Operator.Name}}  
{{.Operator.Address}}  
Email: {{.Operator.Email}}

We have not appointed a data protection officer: the law doesn't require one for a service of our size (§ 38 BDSG).

## What we process and why

| Purpose | What | Legal basis |
| --- | --- | --- |
| Your account | Handle, email address, password (only as a hash), the provider and id of a social login, your settings, the version of the terms you accepted and when | Contract, Art. 6 (1)(b) GDPR |
| Your stream and its ranking | Your sources and subscriptions, votes, saved stories, which stories were shown to you and which you opened, your stats, a "taste" computed from your votes | Contract, Art. 6 (1)(b) GDPR |
| The agent | Your messages to the agent, its answers and the rules you keep{{if .AIOn}}; your messages and the article in question are sent to Anthropic to write the answer{{end}} | Contract, Art. 6 (1)(b) GDPR |
| Friends and recommendations | Friends, friend requests, blocks, the recommendations you send and receive, your notes and comments. Other people only ever see your handle, never your email address | Contract, Art. 6 (1)(b) GDPR |
| Recommending by email (invites) | The address you send a recommendation to is used once, in memory, to send the email. We store only a keyed hash of it (HMAC), to match the invite when its recipient signs up, to keep the limits per address and to honour opt-outs | Legitimate interest of the sender and of {{.AppName}} in personal recommendations, Art. 6 (1)(f) GDPR; the recipient can opt out in every email |
| The morning digest | Your digest settings and a record of each digest sent | Contract, Art. 6 (1)(b) GDPR; you switch it on yourself |
{{- if .BillingOn}}
| The paid plan | Your customer number, subscription and payments at Mollie, and your receipts | Contract, Art. 6 (1)(b) GDPR; keeping receipts is a legal duty, Art. 6 (1)(c) GDPR with § 147 AO and § 14b UStG |
{{- end}}
| Reports and moderation | A report: what was reported, where, why, and if you give them your name and email address; our decision and its reasons; an objection to it | Legal duty, Art. 6 (1)(c) GDPR with Art. 16, 17 and 20 DSA |
| The contact form | Your message, your name if you give it and the email address we answer to (a signed-in person's account address). The form sends it to us by email; {{.AppName}} keeps no copy | Contract or pre-contractual steps, Art. 6 (1)(b) GDPR, where you write about your account; otherwise our legitimate interest in answering, Art. 6 (1)(f) GDPR |
| Security and limits | The IP address and the time of a request, for the limits that stop abuse (for example how many sign-ups an address may try) and in the server's logs; a keyed hash (HMAC) of an email address we send a link or a confirmation to, so one address can't be flooded with our emails | Legitimate interest in a secure service, Art. 6 (1)(f) GDPR |
| Backups | Copies of the database, to recover from a failure | Legitimate interest in not losing your data, Art. 6 (1)(f) GDPR |
| Email we send you | Your address, to send what you asked for (links to confirm your address, reset your password, your export, your digest) | Contract, Art. 6 (1)(b) GDPR |

What you read, like, vote and save is private: it shapes only your own stream. Friends never influence your ranking, and nobody else sees your reading.

The scores and the summaries of articles are made by software about articles, not about you. We make no decisions about you that are based solely on automated processing and have legal or similarly significant effects (Art. 22 GDPR); decisions on reports are made by a person.

To have an account you need to give a handle and an email address; without them we can't provide the service.

## Who receives your data

- **Hosting**: {{if .Operator.HostingProvider}}{{.Operator.HostingProvider}}, {{end}}which runs our servers, database and file storage for us under a data processing agreement (Art. 28 GDPR).
- **Sending email**: {{if .Operator.MailProvider}}{{.Operator.MailProvider}}, {{end}}which delivers our emails for us under a data processing agreement.
{{- if .AIOn}}
- **Anthropic** (Anthropic PBC, USA, and its EU entity): the language models that write summaries, score articles and answer the agent. Anthropic receives article texts and, for the agent, your messages; never your email address. The transfer to the USA is based on the European Commission's adequacy decision for the EU-US Data Privacy Framework (Art. 45 GDPR), under which Anthropic is certified, and where that doesn't apply on the standard contractual clauses (Art. 46 (2)(c) GDPR) in Anthropic's data processing addendum; Anthropic doesn't train its models on this data.
{{- end}}
{{- if .BillingOn}}
- **Mollie** (Mollie B.V., Amsterdam): takes your payments. Mollie is responsible for the payment data you give it; its own privacy policy applies.
{{- end}}
- **Other people** see your handle, your public recommendations and, for your friends, your comments, as the Friends page explains. They never see your email address.

We don't sell data, show ads or use tracking. Opening a page makes no request to anyone but us: fonts are served by us, and we show no pictures from other websites.

## How long we keep it

| What | How long |
| --- | --- |
| Your account and what belongs to it | Until you delete your account |
| Agent conversations | {{period .Retain.AgentConversations}} after the last message |
| Unused invites (the token and the address's keyed hash) | {{period .Retain.Invites}} |
| Uses of the daily limits | {{period .Retain.LimitUses}} |
| That you sent an invite to an address (only the keyed hash of the address) | Until you delete your account, so the same address never gets a second invite from you |
| Opt-outs from invite emails (only the keyed hash of the address) | As long as {{.AppName}} runs, so we never email that address again |
| Your data export | {{period .Retain.Exports}} after it is ready |
| Password reset links | {{period .Retain.PasswordResets}} |
| Sessions (sign-ins) | {{period .Retain.Session}} without activity |
| Records of morning digests | {{period .Retain.DigestSends}} |
| Hits on the digest's story links | {{period .Retain.DigestLinkHits}} |
| Who flagged a score as wrong | {{period .Retain.EvalFlagReaders}}; the flag stays without you |
| Reports and decisions | {{period .Retain.Reports}} after the last decision; the name and email address you gave in a report until we have told you our decision, and at most {{period .Retain.Reports}} |
| Messages from the contact form | In our email inbox, until your request is settled |
| Jobs that failed | {{period .Retain.FailedJobs}} |
| Server logs | {{period .Retain.Logs}} |
| Backups | {{period .Retain.Backups}} |
{{- if .BillingOn}}
| Mollie's notices of payments | {{period .Retain.BillingEvents}} |
{{- end}}
| Receipts | {{years .Retain.ReceiptYears}} from the end of the year they were issued in (§ 147 AO, § 14b UStG); without your email address once you delete your account |

## When you delete your account

Deleting your account (Settings → "Delete my account") removes it at once, in this order: a running subscription is ended, you are signed out everywhere, and everything that belongs to you is deleted: your sources, votes, reading history, stats, rules, agent conversations, friends, requests, blocks, recommendations, comments, invites and digest data. You get a last email to confirm it.

Some things are kept, and why:

- **Receipts** stay for {{years .Retain.ReceiptYears}} from the end of the year they were issued in, because tax law requires it (§ 147 AO, § 14b UStG). They are then linked to an anonymous record of the deleted account, not to you, and no longer hold your email address.
- **Reports you filed** stay, without your name, so that our decisions remain traceable.
- **Reports about your content** stay with the reported text, for {{period .Retain.Reports}} after the last decision, as the record of our moderation (Art. 17 DSA).
- **Your handle** can't be taken by anyone for {{period .Retain.DeletedHandles}}, so nobody can pose as you right away.
- **A keyed hash (HMAC) of your email address** stays for {{period .Retain.GoneAddresses}}, so that no email of ours that was already on its way reaches you after the deletion, apart from its confirmation.
{{- if .BillingOn}}
- **Your customer number at Mollie** stays for {{period .Retain.ClosedBillingCustomers}}, without your account, so that a payment still under way can be matched and refunded.
{{- end}}
- **Backups** still hold your data until they are replaced, at most {{period .Retain.Backups}}.

## Cookies

We only use cookies that are strictly necessary for the service you ask for (§ 25 (2) no. 2 TDDDG), so there is no cookie banner:

- `{{.SessionCookie}}`: keeps you signed in and holds the session; ends after {{period .Retain.Session}} without activity.
- `XSRF-TOKEN`: protects forms against cross-site request forgery.
- `remember_web_…`: only if you choose to stay signed in.
- `locale`: only when you choose a language with the switch; it holds "en" or "de" for a year.

There are no analytics or tracking cookies.

## Your rights

You have the right to access your data (Art. 15 GDPR), to have it corrected (Art. 16), deleted (Art. 17) or restricted (Art. 18), to receive it in a machine-readable form (Art. 20) and to object to processing based on legitimate interests (Art. 21). Settings → "Download my data" gives you everything we hold about you as a ZIP file; Settings → "Delete my account" deletes it. For anything else, write to {{.Operator.Email}}.

You can also complain to a data protection supervisory authority (Art. 77 GDPR){{with .Operator.SupervisoryAuthority}}, for us {{.}}{{end}}.

## Changes

When this policy changes, we say so in the app. Version of the terms in force: {{.Terms.Version}}.
