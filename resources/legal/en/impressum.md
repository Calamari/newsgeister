---
stub: true
---
{{/*
STUB until the product owner writes this text (docs/how-to/legal.md).
Production refuses to start while a page has the stub marker above,
unless LEGAL_ALLOW_STUBS=true. Unreviewed drafts to start from are in
docs/legal/drafts/.
*/ -}}
# Legal notice (Impressum)

This text is still being written.

{{.Operator.Name}}{{with .Operator.Form}}, {{.}}{{end}}  
{{.Operator.Address}}  
Email: {{.Operator.Email}}{{with .Operator.Phone}}  
Phone: {{.}}{{end}}
{{with .Operator.Representative}}
Represented by: {{.}}
{{end}}{{with .Operator.Register}}
Register entry: {{.}}
{{end}}
Or write to us with the [contact form](/contact).
