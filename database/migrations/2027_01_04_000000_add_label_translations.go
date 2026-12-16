package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Labels get a title. English stays on labels (title, and the description
// the labeller reads); label_translations holds the other languages,
// written by the translation job (written_by is the model) or an admin
// (written_by "admin", which the job never overwrites). The fifteen seed
// labels get their German texts here; labels:translate fills in the rest.
func addLabelTranslations(ctx context.Context) error {
	for _, stmt := range []string{
		`alter table labels add column title text not null default ''`,
		`update labels set title = upper(left(replace(key, '_', ' '), 1)) || substr(replace(key, '_', ' '), 2)`,
		`create table label_translations (
			label_id bigint not null references labels (id) on delete cascade,
			language text not null,
			title text not null,
			description text not null,
			written_by text not null,
			created_at timestamp(0) without time zone not null,
			updated_at timestamp(0) without time zone not null,
			primary key (label_id, language)
		)`,
	} {
		if _, err := db.Exec(ctx, stmt); err != nil {
			return err
		}
	}
	for _, l := range seedLabelTexts {
		if _, err := db.Exec(ctx, `update labels set title = $2 where key = $1`, l.key, l.title); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, `
			insert into label_translations (label_id, language, title, description, written_by, created_at, updated_at)
			select id, 'de', $2, $3, 'admin', now() at time zone 'utc', now() at time zone 'utc' from labels where key = $1`,
			l.key, l.titleDE, l.descriptionDE); err != nil {
			return err
		}
	}

	return nil
}

var seedLabelTexts = []struct{ key, title, titleDE, descriptionDE string }{
	{"funding_announcement", "Funding announcement", "Finanzierungsrunde", "Der Artikel meldet, dass ein Unternehmen Geld bekommen hat (eine Finanzierungsrunde, eine Investition, einen Börsengang)."},
	{"product_announcement", "Product announcement", "Produktankündigung", "Der Artikel kündigt ein neues Produkt, eine Funktion, eine Version oder einen Dienst an."},
	{"listicle", "Listicle", "Listenartikel", "Der Artikel ist eine nummerierte Liste oder Aufzählung („10 Wege, …“)."},
	{"opinion", "Opinion", "Meinung", "Der Artikel vertritt eine persönliche Sicht: ein Kommentar, eine Kolumne, ein Essay oder ein Leitartikel."},
	{"press_release", "Press release", "Pressemitteilung", "Der Artikel ist eine Pressemitteilung oder liest sich wie eine, geschrieben von der Organisation, um die es geht."},
	{"sponsored", "Sponsored", "Gesponsert", "Der Artikel ist Werbung, gesponserter oder bezahlter Inhalt oder bewirbt Affiliate-Links."},
	{"politics", "Politics", "Politik", "Der Artikel handelt von Politik, Regierung, Wahlen, Gesetzen oder öffentlicher Ordnung."},
	{"local", "Local", "Lokales", "Der Artikel handelt von einer einzelnen Stadt oder Region und ist vor allem für Menschen dort wichtig."},
	{"technology", "Technology", "Technik", "Der Artikel handelt von Technik, Software, Computern, dem Internet oder KI."},
	{"science", "Science", "Wissenschaft", "Der Artikel handelt von Wissenschaft oder Forschung: Studien, Entdeckungen, Weltraum, Natur."},
	{"economy", "Economy", "Wirtschaft", "Der Artikel handelt von Wirtschaft, Unternehmen, Märkten, Arbeit oder Geld."},
	{"culture", "Culture", "Kultur", "Der Artikel handelt von Kultur: Kunst, Bücher, Film, Musik, Fernsehen, Spiele oder Medien."},
	{"sports", "Sports", "Sport", "Der Artikel handelt von Sport."},
	{"health", "Health", "Gesundheit", "Der Artikel handelt von Gesundheit, Medizin, Krankheit oder Pflege."},
	{"climate", "Climate", "Klima", "Der Artikel handelt vom Klima, vom Klimawandel, von der Umwelt oder der Energiewende."},
}
