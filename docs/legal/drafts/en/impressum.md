{{/*
DRAFT for a lawyer's review (phase 8a). Not legal advice. Every fact about
the operator comes from LEGAL_* config (docs/how-to/legal.md); nothing here
may be filled in by hand. Points to check: whether a phone number or another
fast electronic contact is needed besides the email (§ 5 (1) no. 2 DDG),
the statement on consumer dispute resolution (§ 36 VSBG), and the wording
for the AI summaries (Art. 50 (4) AI Act).
*/ -}}
# Legal notice (Impressum)

## Provider

Information under § 5 of the German Digital Services Act (DDG):

{{.Operator.Name}}{{with .Operator.Form}}, {{.}}{{end}}  
{{.Operator.Address}}
{{with .Operator.Representative}}
Represented by: {{.}}
{{end}}{{with .Operator.Register}}
Register entry: {{.}}
{{end}}
## Contact

Email: {{.Operator.Email}}  
{{with .Operator.Phone}}Phone: {{.}}{{end}}

Or write to us with the [contact form](/contact).

{{with .Operator.VATID}}VAT identification number under § 27a UStG: {{.}}
{{end}}
## Responsible for the editorial content

Responsible under § 18 (2) of the German Interstate Media Treaty (MStV) for the content {{.AppName}} writes itself, such as the summaries of articles:

{{.Operator.EditorialResponsible}}  
{{.Operator.EditorialAddress}}

The summaries ("What") and the scores (Facts, Hype, AI) are generated automatically by language models and marked as such. They can be wrong. The articles themselves belong to their publishers; {{.AppName}} shows their title, a short excerpt of at most {{.ExcerptLength}} characters and a link to the original.

## Contact point under the Digital Services Act

Our single point of contact for authorities, the European Commission and the European Board for Digital Services (Art. 11 DSA) and for the people who use {{.AppName}} (Art. 12 DSA) is the email address {{.Operator.Email}}. You can write to us in German or English.

To report content you think is illegal or against our terms, use "Report" next to it, or the report form at [{{.AppURL}}/reports/new]({{.AppURL}}/reports/new).

## Consumer dispute resolution

We are neither obliged nor willing to take part in dispute resolution proceedings before a consumer arbitration board (§ 36 VSBG).
