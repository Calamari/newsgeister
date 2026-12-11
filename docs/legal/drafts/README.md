# Drafts of the legal texts (unreviewed)

These are the Impressum, privacy policy and terms drafted in phase 8a, in English and German. **Nobody has reviewed them, and they are not legal advice.** They are starting material: the product owner may use them, change them or ignore them when writing the real texts.

They are not served. The app serves `resources/legal/{en,de}/*.md`, which are stubs until the real texts are there; `docs/how-to/legal.md` says how to replace the stubs and remove their marker.

The drafts are Markdown with Go templates, like the served pages, and get the same data (`.Operator.*`, `.Retain.*`, `.AppName` and so on). Each file starts with a comment listing the points the drafter thought needed a lawyer's look. `TestThePrivacyPolicyQuotesTheRetentionPeriods` renders the privacy draft and checks that it quotes the retention periods from `internal/domain/retention.go`.
