{{/*
ENTWURF zur Prüfung durch eine Anwältin oder einen Anwalt (Phase 8a). Keine
Rechtsberatung. Zu prüfen: die Rechtsgrundlage je Zweck; die Grundlage der
Übermittlung an Anthropic (das EU-US Data Privacy Framework, Art. 45 DSGVO,
wenn Anthropic danach zertifiziert ist, ersatzweise die
Standardvertragsklauseln seines DPA: aktuelle Zertifizierung und DPA
prüfen); die Aussage, dass keine Datenschutzbeauftragte nötig ist (§ 38
BDSG: weniger als 20 Personen ständig mit personenbezogenen Daten befasst,
keine Kerntätigkeit nach Art. 37 DSGVO); die Speicherfristen (sie kommen aus
internal/domain/retention.go und werden dort geändert); die Frist für Belege
(8 Jahre seit dem BEG IV) und ob ein Beleg ohne die E-Mail-Adresse des
Käufers aufbewahrt werden darf (eine Frage an die Steuerberatung,
docs/how-to/legal.md); das Kontaktformular; und der Abschnitt zu Cookies
(§ 25 TDDDG).
*/ -}}
# Datenschutzerklärung

Diese Erklärung sagt, welche personenbezogenen Daten {{.AppName}} verarbeitet, wozu, auf welcher Rechtsgrundlage, wer sie erhält und wie lange sie gespeichert werden (Art. 13 DSGVO).

## Verantwortlich

{{.Operator.Name}}  
{{.Operator.Address}}  
E-Mail: {{.Operator.Email}}

Eine Datenschutzbeauftragte oder einen Datenschutzbeauftragten haben wir nicht benannt: Für einen Dienst unserer Größe ist das nicht vorgeschrieben (§ 38 BDSG).

## Was wir verarbeiten und wozu

| Zweck | Was | Rechtsgrundlage |
| --- | --- | --- |
| Dein Konto | Handle, E-Mail-Adresse, Passwort (nur als Hash), Anbieter und Kennung eines Social Logins, deine Einstellungen, die Version der Nutzungsbedingungen, die du akzeptiert hast, und wann | Vertrag, Art. 6 Abs. 1 lit. b DSGVO |
| Dein Stream und seine Reihenfolge | Deine Quellen und Abos, Bewertungen, gespeicherte Artikel, welche Artikel dir gezeigt wurden und welche du geöffnet hast, deine Statistik, ein aus deinen Bewertungen berechneter „Geschmack“ | Vertrag, Art. 6 Abs. 1 lit. b DSGVO |
| Der Agent | Deine Nachrichten an den Agenten, seine Antworten und deine Regeln{{if .AIOn}}; deine Nachrichten und der betreffende Artikel gehen an Anthropic, um die Antwort zu schreiben{{end}} | Vertrag, Art. 6 Abs. 1 lit. b DSGVO |
| Freunde und Empfehlungen | Freunde, Freundschaftsanfragen, Blockierungen, die Empfehlungen, die du sendest und bekommst, deine Notizen und Kommentare. Andere sehen nur deinen Handle, nie deine E-Mail-Adresse | Vertrag, Art. 6 Abs. 1 lit. b DSGVO |
| Empfehlen per E-Mail (Einladungen) | Die Adresse, an die du eine Empfehlung schickst, wird einmal im Arbeitsspeicher benutzt, um die E-Mail zu senden. Wir speichern nur einen Schlüssel-Hash davon (HMAC), um die Einladung bei der Anmeldung zuzuordnen, die Grenzen je Adresse einzuhalten und Abmeldungen zu beachten | Berechtigtes Interesse der Absenderin oder des Absenders und von {{.AppName}} an persönlichen Empfehlungen, Art. 6 Abs. 1 lit. f DSGVO; die Empfängerin oder der Empfänger kann sich in jeder E-Mail abmelden |
| Der Morgen-Digest | Deine Digest-Einstellungen und ein Eintrag zu jedem gesendeten Digest | Vertrag, Art. 6 Abs. 1 lit. b DSGVO; du schaltest ihn selbst ein |
{{- if .BillingOn}}
| Der bezahlte Tarif | Deine Kundennummer, dein Abo und deine Zahlungen bei Mollie und deine Belege | Vertrag, Art. 6 Abs. 1 lit. b DSGVO; die Aufbewahrung der Belege ist gesetzliche Pflicht, Art. 6 Abs. 1 lit. c DSGVO mit § 147 AO und § 14b UStG |
{{- end}}
| Meldungen und Moderation | Eine Meldung: was gemeldet wurde, wo, warum und, wenn du sie angibst, dein Name und deine E-Mail-Adresse; unsere Entscheidung und ihre Gründe; ein Widerspruch dagegen | Rechtliche Pflicht, Art. 6 Abs. 1 lit. c DSGVO mit Art. 16, 17 und 20 DSA |
| Das Kontaktformular | Deine Nachricht, dein Name, wenn du ihn angibst, und die E-Mail-Adresse, an die wir antworten (bei Angemeldeten die Adresse des Kontos). Das Formular schickt sie uns per E-Mail; {{.AppName}} behält keine Kopie | Vertrag oder vorvertragliche Maßnahmen, Art. 6 Abs. 1 lit. b DSGVO, wenn du zu deinem Konto schreibst; sonst unser berechtigtes Interesse, dir zu antworten, Art. 6 Abs. 1 lit. f DSGVO |
| Sicherheit und Grenzen | IP-Adresse und Zeitpunkt einer Anfrage, für die Grenzen gegen Missbrauch (etwa wie viele Anmeldungen eine Adresse versuchen darf) und in den Server-Logs; ein Schlüssel-Hash (HMAC) einer E-Mail-Adresse, an die wir einen Link oder eine Bestätigung schicken, damit keine Adresse mit unseren E-Mails überhäuft werden kann | Berechtigtes Interesse an einem sicheren Dienst, Art. 6 Abs. 1 lit. f DSGVO |
| Sicherungen | Kopien der Datenbank, um nach einem Ausfall nichts zu verlieren | Berechtigtes Interesse, deine Daten nicht zu verlieren, Art. 6 Abs. 1 lit. f DSGVO |
| E-Mails an dich | Deine Adresse, um zu senden, worum du gebeten hast (Bestätigungslinks, Passwort zurücksetzen, deinen Export, deinen Digest) | Vertrag, Art. 6 Abs. 1 lit. b DSGVO |

Was du liest, bewertest und speicherst, ist privat: Es beeinflusst nur deinen eigenen Stream. Freunde beeinflussen deine Reihenfolge nie, und niemand sonst sieht, was du liest.

Die Bewertungen und Zusammenfassungen erstellt Software über Artikel, nicht über dich. Wir treffen keine Entscheidungen über dich, die ausschließlich auf automatisierter Verarbeitung beruhen und dir gegenüber rechtliche oder ähnlich erhebliche Wirkung haben (Art. 22 DSGVO); über Meldungen entscheidet ein Mensch.

Für ein Konto brauchst du einen Handle und eine E-Mail-Adresse; ohne sie können wir den Dienst nicht erbringen.

## Wer deine Daten erhält

- **Hosting**: {{if .Operator.HostingProvider}}{{.Operator.HostingProvider}}, {{end}}betreibt unsere Server, Datenbank und Dateiablage in unserem Auftrag (Auftragsverarbeitung, Art. 28 DSGVO).
- **E-Mail-Versand**: {{if .Operator.MailProvider}}{{.Operator.MailProvider}}, {{end}}stellt unsere E-Mails in unserem Auftrag zu (Auftragsverarbeitung).
{{- if .AIOn}}
- **Anthropic** (Anthropic PBC, USA, und ihre Gesellschaft in der EU): die Sprachmodelle, die Zusammenfassungen schreiben, Artikel bewerten und dem Agenten antworten. Anthropic erhält Artikeltexte und, für den Agenten, deine Nachrichten, nie deine E-Mail-Adresse. Die Übermittlung in die USA stützt sich auf den Angemessenheitsbeschluss der Europäischen Kommission zum EU-US Data Privacy Framework (Art. 45 DSGVO), nach dem Anthropic zertifiziert ist, und wo er nicht greift auf die Standardvertragsklauseln (Art. 46 Abs. 2 lit. c DSGVO) im Auftragsverarbeitungsvertrag von Anthropic; Anthropic trainiert seine Modelle nicht mit diesen Daten.
{{- end}}
{{- if .BillingOn}}
- **Mollie** (Mollie B.V., Amsterdam): wickelt deine Zahlungen ab. Für die Zahlungsdaten, die du Mollie gibst, ist Mollie verantwortlich; es gilt die Datenschutzerklärung von Mollie.
{{- end}}
- **Andere Menschen** sehen deinen Handle, deine öffentlichen Empfehlungen und, als deine Freunde, deine Kommentare, wie die Seite Freunde es erklärt. Deine E-Mail-Adresse sehen sie nie.

Wir verkaufen keine Daten, zeigen keine Werbung und verwenden kein Tracking. Beim Öffnen einer Seite geht keine Anfrage an andere als uns: Schriften liefern wir selbst aus, und wir zeigen keine Bilder von anderen Websites.

## Wie lange wir speichern

| Was | Wie lange |
| --- | --- |
| Dein Konto und was dazugehört | Bis du dein Konto löschst |
| Gespräche mit dem Agenten | {{period .Retain.AgentConversations}} nach der letzten Nachricht |
| Nicht genutzte Einladungen (das Token und der Schlüssel-Hash der Adresse) | {{period .Retain.Invites}} |
| Nutzungen der Tagesgrenzen | {{period .Retain.LimitUses}} |
| Dass du eine Einladung an eine Adresse geschickt hast (nur der Schlüssel-Hash der Adresse) | Bis du dein Konto löschst, damit dieselbe Adresse nie eine zweite Einladung von dir bekommt |
| Abmeldungen von Einladungs-E-Mails (nur der Schlüssel-Hash der Adresse) | Solange {{.AppName}} läuft, damit wir diese Adresse nie wieder anschreiben |
| Dein Datenexport | {{period .Retain.Exports}}, nachdem er fertig ist |
| Links zum Zurücksetzen des Passworts | {{period .Retain.PasswordResets}} |
| Sitzungen (Anmeldungen) | {{period .Retain.Session}} ohne Aktivität |
| Einträge zu Morgen-Digests | {{period .Retain.DigestSends}} |
| Aufrufe der Artikel-Links im Digest | {{period .Retain.DigestLinkHits}} |
| Wer eine Bewertung als falsch markiert hat | {{period .Retain.EvalFlagReaders}}; die Markierung bleibt ohne dich |
| Meldungen und Entscheidungen | {{period .Retain.Reports}} nach der letzten Entscheidung; Name und E-Mail-Adresse, die du in einer Meldung angibst, bis wir dir unsere Entscheidung mitgeteilt haben, höchstens {{period .Retain.Reports}} |
| Nachrichten über das Kontaktformular | In unserem E-Mail-Postfach, bis dein Anliegen erledigt ist |
| Fehlgeschlagene Aufträge | {{period .Retain.FailedJobs}} |
| Server-Logs | {{period .Retain.Logs}} |
| Sicherungen | {{period .Retain.Backups}} |
{{- if .BillingOn}}
| Mitteilungen von Mollie zu Zahlungen | {{period .Retain.BillingEvents}} |
{{- end}}
| Belege | {{years .Retain.ReceiptYears}} ab dem Ende des Jahres, in dem sie ausgestellt wurden (§ 147 AO, § 14b UStG); ohne deine E-Mail-Adresse, sobald du dein Konto löschst |

## Wenn du dein Konto löschst

Das Löschen deines Kontos (Einstellungen → „Mein Konto löschen“) entfernt es sofort, in dieser Reihenfolge: Ein laufendes Abo wird beendet, du wirst überall abgemeldet, und alles, was zu dir gehört, wird gelöscht: deine Quellen, Bewertungen, dein Leseverlauf, deine Statistik, Regeln, Gespräche mit dem Agenten, Freunde, Anfragen, Blockierungen, Empfehlungen, Kommentare, Einladungen und Digest-Daten. Zum Schluss bekommst du eine E-Mail zur Bestätigung.

Manches bleibt, und zwar aus diesen Gründen:

- **Belege** bleiben {{years .Retain.ReceiptYears}} ab dem Ende des Jahres ihrer Ausstellung, weil das Steuerrecht es verlangt (§ 147 AO, § 14b UStG). Sie hängen dann an einem anonymen Eintrag des gelöschten Kontos, nicht an dir, und enthalten deine E-Mail-Adresse nicht mehr.
- **Meldungen, die du abgegeben hast,** bleiben ohne deinen Namen, damit unsere Entscheidungen nachvollziehbar bleiben.
- **Meldungen zu deinen Inhalten** bleiben mit dem gemeldeten Text {{period .Retain.Reports}} nach der letzten Entscheidung, als Nachweis unserer Moderation (Art. 17 DSA).
- **Dein Handle** kann {{period .Retain.DeletedHandles}} lang niemand übernehmen, damit sich niemand sofort als du ausgeben kann.
- **Ein Schlüssel-Hash (HMAC) deiner E-Mail-Adresse** bleibt {{period .Retain.GoneAddresses}}, damit keine E-Mail von uns, die schon unterwegs war, dich nach der Löschung noch erreicht, außer ihrer Bestätigung.
{{- if .BillingOn}}
- **Deine Kundennummer bei Mollie** bleibt {{period .Retain.ClosedBillingCustomers}}, ohne dein Konto, damit eine noch laufende Zahlung zugeordnet und erstattet werden kann.
{{- end}}
- **Sicherungen** enthalten deine Daten noch, bis sie ersetzt werden, höchstens {{period .Retain.Backups}}.

## Cookies

Wir verwenden nur Cookies, die für den Dienst, den du nutzt, unbedingt nötig sind (§ 25 Abs. 2 Nr. 2 TDDDG); deshalb gibt es keinen Cookie-Banner:

- `{{.SessionCookie}}`: hält dich angemeldet und enthält die Sitzung; endet nach {{period .Retain.Session}} ohne Aktivität.
- `XSRF-TOKEN`: schützt Formulare vor Cross-Site-Request-Forgery.
- `remember_web_…`: nur wenn du angemeldet bleiben möchtest.
- `locale`: nur wenn du mit dem Umschalter eine Sprache wählst; es enthält „en“ oder „de“ für ein Jahr.

Es gibt keine Analyse- oder Tracking-Cookies.

## Deine Rechte

Du hast das Recht auf Auskunft (Art. 15 DSGVO), Berichtigung (Art. 16), Löschung (Art. 17), Einschränkung der Verarbeitung (Art. 18), Datenübertragbarkeit (Art. 20) und Widerspruch gegen Verarbeitungen auf Grundlage berechtigter Interessen (Art. 21). Einstellungen → „Meine Daten herunterladen“ gibt dir alles, was wir über dich gespeichert haben, als ZIP-Datei; Einstellungen → „Mein Konto löschen“ löscht es. Für alles andere schreib an {{.Operator.Email}}.

Du kannst dich außerdem bei einer Datenschutz-Aufsichtsbehörde beschweren (Art. 77 DSGVO){{with .Operator.SupervisoryAuthority}}, für uns zuständig ist {{.}}{{end}}.

## Änderungen

Wenn sich diese Erklärung ändert, sagen wir es in der App. Geltende Version der Nutzungsbedingungen: {{.Terms.Version}}.
