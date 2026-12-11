---
stub: true
---
{{/*
STUB until the product owner writes this text (docs/how-to/legal.md).
Production refuses to start while a page has the stub marker above,
unless LEGAL_ALLOW_STUBS=true. Unreviewed drafts to start from are in
docs/legal/drafts/.
*/ -}}
# Impressum

Dieser Text wird gerade geschrieben.

{{.Operator.Name}}{{with .Operator.Form}}, {{.}}{{end}}  
{{.Operator.Address}}  
E-Mail: {{.Operator.Email}}{{with .Operator.Phone}}  
Telefon: {{.}}{{end}}
{{with .Operator.Representative}}
Vertreten durch: {{.}}
{{end}}{{with .Operator.Register}}
Registereintrag: {{.}}
{{end}}
Oder schreib uns über das [Kontaktformular](/contact).
