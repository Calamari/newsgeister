{{/*
ENTWURF zur Prüfung durch eine Anwältin oder einen Anwalt (Phase 8a). Keine
Rechtsberatung. Zu prüfen: die Haftungsklausel (§§ 307–309 BGB), das
Mindestalter, die Ankündigung von Änderungen (§ 308 Nr. 5 BGB), die
Kündigungsfristen und, bevor die Bezahlung eingeschaltet wird, die
Bedingungen des bezahlten Tarifs mit der Widerrufsbelehrung (§§ 312g, 355,
356 Abs. 5 BGB; Muster in Anlage 1 EGBGB) und der Kündigungsbutton
(§ 312k BGB). Für eine neue Version diesen Text und
internal/legal.CurrentTerms ändern (docs/how-to/legal.md).

Abschnitt 8, für die Anwältin oder den Anwalt: Eine Klausel, nach der
Schweigen als Zustimmung zu geänderten Bedingungen gilt, ist gegenüber
Verbrauchern unwirksam (§ 307 BGB; BGH, Urteil vom 27. April 2021, XI ZR
26/20, zu Banken-AGB, vielfach auf andere Verbraucherverträge übertragen),
und § 308 Nr. 5 BGB lässt fingierte Erklärungen nur eng zu. Deshalb gilt
eine Änderung erst, wenn die Person ihr zustimmt (Button „Akzeptieren“ im
Banner, POST /terms/acceptance); der Code setzt users.terms_version nie ohne
diesen Klick oder das Häkchen bei der Registrierung
(tests/feature/legal_test.go). Bitte die Formulierung prüfen und was wir
mit jemandem tun dürfen, der nie zustimmt (Kündigungsfrist in Abschnitt 9).
*/ -}}
# Nutzungsbedingungen

Version {{.Terms.Version}}. Diese Bedingungen gelten zwischen dir und {{.Operator.Name}} („wir“), dem Anbieter von {{.AppName}} (siehe [Impressum](/impressum)).

## 1. Was {{.AppName}} ist

{{.AppName}} sammelt die Artikel der Nachrichtenquellen und Feeds, die du wählst, in einem Stream, sortiert nach dem, was dir gefällt. Software bewertet jeden Artikel nach Fakten, Hype und KI und schreibt eine kurze Zusammenfassung. Bewertungen und Zusammenfassungen entstehen automatisch, können falsch sein und sind keine Beratung. Zu jedem Artikel zeigen wir den Titel, unsere eigene Zusammenfassung, einen kurzen Auszug von höchstens {{.ExcerptLength}} Zeichen und einen Link zum Original; die Artikel gehören ihren Verlagen.

Mit Freunden kannst du Artikel empfehlen und darüber sprechen. Was du liest, bleibt privat.

## 2. Dein Konto

- Du musst mindestens 16 Jahre alt sein.
- Ein Konto pro Person. Dein Handle ist dein öffentlicher Name; er darf sich nicht als jemand anderes ausgeben und nicht gegen die Regeln in Abschnitt 4 verstoßen.
- Gib dein Passwort nicht weiter. Sag uns unter {{.Operator.Email}} Bescheid, wenn du glaubst, dass jemand anderes dein Konto nutzt.

## 3. Tarife

{{if .BillingOn -}}
Der kostenlose Tarif kostet nichts. Der bezahlte Tarif kostet {{.PriceMonthly}} im Monat oder {{.PriceYearly}} im Jahr, im Voraus über Mollie bezahlt; die Preise sind Endpreise. Er verlängert sich, bis du ihn kündigst, was du jederzeit in den Einstellungen zum Ende des bezahlten Zeitraums tun kannst. Die Einzelheiten, auch dein Widerrufsrecht als Verbraucherin oder Verbraucher, zeigen wir dir vor der Zahlung.
{{- else -}}
Derzeit gibt es nur den kostenlosen Tarif, und er kostet nichts. Bieten wir später einen bezahlten Tarif an, sagen diese Bedingungen, was er enthält und kostet, bevor jemand ihn kaufen kann, und für den kostenlosen Tarif ändert sich nichts ohne deine Zustimmung (Abschnitt 8).
{{- end}}

## 4. Deine Inhalte und dein Verhalten

Was du schreibst (Notizen zu Empfehlungen, Kommentare), gehört dir, und du bist dafür verantwortlich. Du erlaubst uns, es zu speichern und den Menschen zu zeigen, mit denen du es teilst, solange es auf {{.AppName}} steht.

Nutze {{.AppName}} nicht, um:

- Rechtswidriges zu veröffentlichen, etwa Beleidigungen, Drohungen, Volksverhetzung oder Inhalte, die Rechte anderer verletzen;
- andere zu belästigen, zu bedrohen oder dich als jemand anderes auszugeben;
- Spam zu senden oder Einladungen für Werbung zu nutzen;
- Grenzen zu umgehen, Daten anderer zu sammeln oder den Dienst zu stören.

## 5. Meldungen und Moderation

Jede und jeder, angemeldet oder nicht, kann Inhalte melden, die sie oder er für rechtswidrig oder für einen Verstoß gegen diese Bedingungen hält, mit „Melden“ daneben oder mit dem Meldeformular. Wir bestätigen eine Meldung, wenn du eine E-Mail-Adresse angibst, entscheiden sorgfältig und teilen dir unsere Entscheidung mit.

Wenn wir deine Inhalte entfernen oder dein Konto einschränken, sagen wir dir, was, warum, auf welcher Grundlage (Gesetz oder diese Bedingungen) und ob es automatisiert geschah, und wie du widersprechen kannst. Du kannst jeder Entscheidung einmal widersprechen; dann prüft ein Mensch sie erneut und teilt dir das Ergebnis mit. Der Rechtsweg bleibt dir offen. Wer wiederholt offensichtlich rechtswidrige Inhalte veröffentlicht oder wiederholt offensichtlich unbegründete Meldungen schickt, dessen Konto oder Meldungen können wir nach einer Warnung für eine angemessene Zeit sperren (Art. 23 DSA).

## 6. Verfügbarkeit

Wir arbeiten daran, dass {{.AppName}} erreichbar ist, können aber nicht versprechen, dass es immer so ist, noch dass sich jede Quelle lesen lässt. Wir dürfen Funktionen ändern, solange der Dienst für dich zumutbar bleibt.

## 7. Haftung

Wir haften unbeschränkt bei Vorsatz und grober Fahrlässigkeit, bei Verletzung von Leben, Körper oder Gesundheit und nach dem Produkthaftungsgesetz. Bei leichter Fahrlässigkeit haften wir nur für die Verletzung einer Pflicht, deren Erfüllung den Vertrag überhaupt erst möglich macht und auf die du vertrauen darfst (Kardinalpflicht), und nur für den vertragstypischen, vorhersehbaren Schaden. Im Übrigen haften wir für leichte Fahrlässigkeit nicht.

## 8. Änderungen dieser Bedingungen

Wir dürfen Änderungen dieser Bedingungen aus einem triftigen Grund vorschlagen, etwa für eine neue Funktion oder wegen einer Gesetzesänderung. Wir zeigen dir die Änderung in der App und bitten dich, ihr zuzustimmen. Eine Änderung gilt für dich erst, wenn du ihr zustimmst; dein Schweigen ist nie eine Zustimmung. Bis dahin gilt weiter die Fassung, der du zuletzt zugestimmt hast. Können wir dir {{.AppName}} unter ihr nicht weiter anbieten, dürfen wir den Vertrag kündigen, wie Abschnitt 9 es sagt.

## 9. Vertragsende

Du kannst den Vertrag jederzeit beenden, indem du dein Konto in den Einstellungen löschst. Wir können ihn mit einer Frist von vier Wochen kündigen oder sofort aus wichtigem Grund, etwa bei einem schweren Verstoß gegen Abschnitt 4.

## 10. Schlussbestimmungen

Es gilt deutsches Recht unter Ausschluss des UN-Kaufrechts. Bist du Verbraucherin oder Verbraucher, bleibt der zwingende Verbraucherschutz des Landes, in dem du lebst, unberührt.
