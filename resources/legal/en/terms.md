{{/*
DRAFT for a lawyer's review (phase 8a). Not legal advice. Points to check:
the liability clause (§§ 307–309 BGB), the minimum age, the notice for
changes to the terms (§ 308 no. 5 BGB), the termination periods, and, before
billing is switched on, the paid plan's terms with the consumer's right of
withdrawal (§§ 312g, 355, 356 (5) BGB; the model notice in Annex 1 EGBGB)
and the "contracts can be cancelled here" button (§ 312k BGB).
To publish a new version, change this text and internal/legal.CurrentTerms
(docs/how-to/legal.md).

Section 8, for the lawyer: a clause that deems silence to be acceptance of
changed terms is void against consumers (§ 307 BGB; BGH, 27 April 2021, XI
ZR 26/20, on banks' terms, widely applied to other consumer contracts), and
§ 308 no. 5 BGB allows deemed declarations only under narrow conditions.
So a change applies to a person only once they accept it (the banner's
Accept button, POST /terms/acceptance); the code never sets
users.terms_version without that click or the box at sign-up
(tests/feature/legal_test.go). Please check the wording, and what we may do
with someone who never accepts (section 9's notice period).
*/ -}}
# Terms of service

Version {{.Terms.Version}}. These terms apply between you and {{.Operator.Name}} ("we"), the provider of {{.AppName}} (see the [legal notice](/impressum)).

## 1. What {{.AppName}} is

{{.AppName}} collects the stories of the news sources and feeds you choose into one stream, ranked by what you like. Software scores each story for facts, hype and AI and writes a short summary. The scores and summaries are made automatically, can be wrong and are no advice. For each story we show its title, our own summary, a short excerpt of at most {{.ExcerptLength}} characters and a link to the original; the stories belong to their publishers.

With friends you can recommend stories and talk about them. Your reading stays private.

## 2. Your account

- You must be at least 16 years old.
- One account per person. Your handle is your public name; it must not pose as someone else or break the rules in section 4.
- Keep your password to yourself. Tell us at {{.Operator.Email}} if you think someone else uses your account.

## 3. Plans

{{if .BillingOn -}}
The free plan costs nothing. The paid plan costs {{.PriceMonthly}} a month or {{.PriceYearly}} a year, paid in advance through Mollie; the prices are final prices. It renews until you cancel it, which you can do at any time in Settings, to the end of the period you paid for. The details, including your right of withdrawal as a consumer, are shown before you pay.
{{- else -}}
Right now there is only the free plan, and it costs nothing. If we offer a paid plan later, these terms will say what it includes and costs before anyone can buy it, and nothing changes for the free plan without your consent (section 8).
{{- end}}

## 4. Your content and conduct

What you write (notes on recommendations, comments) is yours, and you are responsible for it. You allow us to store it and show it to the people you share it with, as long as it is on {{.AppName}}.

Don't use {{.AppName}} to:

- post anything illegal, such as insults, threats, incitement or content that infringes someone's rights;
- harass, threaten or pose as other people;
- send spam or use invites for advertising;
- get around limits, collect other people's data or disturb the service.

## 5. Reports and moderation

Anyone, signed in or not, can report content they think is illegal or against these terms, with "Report" next to it or with the report form. We confirm a report when you give an email address, decide on it with care and tell you our decision.

When we remove your content or limit your account, we tell you what, why, on which basis (the law or these terms) and whether it was automated, and how you can object. You can object once to each decision; a person then looks at it again and tells you the outcome. You can also go to court. If someone repeatedly posts clearly illegal content or repeatedly sends clearly unfounded reports, we can suspend their account or their reports for a reasonable time after a warning (Art. 23 DSA).

## 6. Availability

We work to keep {{.AppName}} available, but we can't promise that it always is, nor that every source can be read. We may change features as long as the service stays reasonable for you.

## 7. Liability

We are liable without limit for intent and gross negligence, for injury to life, body or health, and under the Product Liability Act. For slight negligence we are liable only for breaching an obligation whose fulfilment makes the contract possible in the first place and on which you may rely (a cardinal obligation), and only for the damage typical and foreseeable for this kind of contract. Otherwise we are not liable for slight negligence.

## 8. Changes to these terms

We may propose changes to these terms for a valid reason, such as a new feature or a change in the law. We show you the change in the app and ask you to accept it. A change applies to you only once you accept it; your silence is never acceptance. Until you accept, the version you accepted last keeps applying. If we can't keep offering {{.AppName}} to you under it, we may end the contract as section 9 says.

## 9. Ending the contract

You can end the contract at any time by deleting your account in Settings. We can end it with four weeks' notice, or at once for an important reason, such as a serious breach of section 4.

## 10. Final provisions

German law applies, without the UN Convention on Contracts for the International Sale of Goods. If you are a consumer, the mandatory consumer protection of the country you live in still applies.
