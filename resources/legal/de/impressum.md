{{/*
ENTWURF zur Prüfung durch eine Anwältin oder einen Anwalt (Phase 8a). Keine
Rechtsberatung. Alle Angaben zum Betreiber kommen aus der Konfiguration
LEGAL_* (docs/how-to/legal.md) und werden hier nie von Hand eingetragen. Zu
prüfen: ob neben der E-Mail eine Telefonnummer oder ein anderer schneller
elektronischer Kontakt nötig ist (§ 5 Abs. 1 Nr. 2 DDG), die Erklärung zur
Verbraucherstreitbeilegung (§ 36 VSBG) und der Hinweis auf die KI-Zusammen-
fassungen (Art. 50 Abs. 4 KI-Verordnung).
*/ -}}
# Impressum

## Anbieter

Angaben gemäß § 5 Digitale-Dienste-Gesetz (DDG):

{{.Operator.Name}}{{with .Operator.Form}}, {{.}}{{end}}  
{{.Operator.Address}}
{{with .Operator.Representative}}
Vertreten durch: {{.}}
{{end}}{{with .Operator.Register}}
Registereintrag: {{.}}
{{end}}
## Kontakt

E-Mail: {{.Operator.Email}}  
{{with .Operator.Phone}}Telefon: {{.}}{{end}}

Oder schreib uns über das [Kontaktformular](/contact).

{{with .Operator.VATID}}Umsatzsteuer-Identifikationsnummer gemäß § 27a UStG: {{.}}
{{end}}
## Verantwortlich für die redaktionellen Inhalte

Verantwortlich gemäß § 18 Abs. 2 Medienstaatsvertrag (MStV) für die Inhalte, die {{.AppName}} selbst schreibt, etwa die Zusammenfassungen von Artikeln:

{{.Operator.EditorialResponsible}}  
{{.Operator.EditorialAddress}}

Die Zusammenfassungen („Was“) und die Bewertungen (Fakten, Hype, KI) erstellen Sprachmodelle automatisch; sie sind als solche gekennzeichnet und können falsch sein. Die Artikel selbst gehören ihren Verlagen; {{.AppName}} zeigt den Titel, einen kurzen Auszug von höchstens {{.ExcerptLength}} Zeichen und einen Link zum Original.

## Kontaktstelle nach dem Digital Services Act

Unsere zentrale Kontaktstelle für Behörden, die Europäische Kommission und das Europäische Gremium für digitale Dienste (Art. 11 DSA) und für die Menschen, die {{.AppName}} nutzen (Art. 12 DSA), ist die E-Mail-Adresse {{.Operator.Email}}. Du kannst uns auf Deutsch oder Englisch schreiben.

Inhalte, die du für rechtswidrig oder für einen Verstoß gegen unsere Nutzungsbedingungen hältst, meldest du über „Melden“ daneben oder über das Meldeformular unter [{{.AppURL}}/reports/new]({{.AppURL}}/reports/new).

## Verbraucherstreitbeilegung

Wir sind nicht verpflichtet und nicht bereit, an Streitbeilegungsverfahren vor einer Verbraucherschlichtungsstelle teilzunehmen (§ 36 VSBG).
