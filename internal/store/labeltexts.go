package store

import (
	"context"
	"time"
)

// WrittenByAdmin marks a label translation an admin wrote; the
// translation job never overwrites it.
const WrittenByAdmin = "admin"

// LabelText is a label's title and description in one language. The
// source language's (English) is the label's own; WrittenBy is empty
// there, else the model that translated it or WrittenByAdmin.
type LabelText struct {
	Language    string     `json:"language"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	WrittenBy   string     `json:"writtenBy"`
	UpdatedAt   *time.Time `json:"updatedAt"`
}

// LabelTitles maps every label's key to its title in the language, or
// the English title where the language has none (yet).
func (s *Store) LabelTitles(ctx context.Context, language string) (map[string]string, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select l.key, coalesce(nullif(t.title, ''), l.title) from labels l
		left join label_translations t on t.label_id = l.id and t.language = $1`, language)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	titles := map[string]string{}
	for rows.Next() {
		var key, title string
		if err := rows.Scan(&key, &title); err != nil {
			return nil, err
		}
		titles[key] = title
	}

	return titles, rows.Err()
}

// LabelTranslations are the label's translations, by language.
func (s *Store) LabelTranslations(ctx context.Context, id int64) (map[string]LabelText, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select language, title, description, written_by, updated_at from label_translations
		where label_id = $1 order by language`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	texts := map[string]LabelText{}
	for rows.Next() {
		var (
			t       LabelText
			updated time.Time
		)
		if err := rows.Scan(&t.Language, &t.Title, &t.Description, &t.WrittenBy, &updated); err != nil {
			return nil, err
		}
		updated = updated.UTC()
		t.UpdatedAt = &updated
		texts[t.Language] = t
	}

	return texts, rows.Err()
}

// SaveLabelTranslation stores the label's title and description in the
// language. A translation by a model (writtenBy not WrittenByAdmin) leaves
// an admin's alone; saved says whether it was stored. A non-empty of is
// the English title the text translates: when the label's title has
// changed since, nothing is stored, and the job queued by the change
// translates the new one.
func (s *Store) SaveLabelTranslation(ctx context.Context, id int64, t LabelText, of string) (saved bool, err error) {
	n, err := s.exec(ctx, `
		insert into label_translations as lt (label_id, language, title, description, written_by, created_at, updated_at)
		select id, $2, $3, $4, $5, $6, $6 from labels where id = $1 and ($8 = '' or title = $8)
		on conflict (label_id, language) do update set
			title = excluded.title, description = excluded.description,
			written_by = excluded.written_by, updated_at = excluded.updated_at
		where excluded.written_by = $7 or lt.written_by <> $7`,
		id, t.Language, t.Title, t.Description, t.WrittenBy, s.now(ctx), WrittenByAdmin, of)

	return n > 0, err
}

// SetLabelTitle changes the label's English title. The models'
// translations of the old title go, so that the translation job writes
// them again; an admin's stay.
func (s *Store) SetLabelTitle(ctx context.Context, id int64, title string) (changed bool, err error) {
	n, err := s.exec(ctx, `update labels set title = $2, updated_at = $3 where id = $1 and title <> $2`,
		id, title, s.now(ctx))
	if err != nil || n == 0 {
		return false, err
	}
	_, err = s.exec(ctx, `delete from label_translations where label_id = $1 and written_by <> $2`, id, WrittenByAdmin)

	return true, err
}

// UntranslatedLabels are the labels, merged ones aside, that lack a
// translation into one of the languages.
func (s *Store) UntranslatedLabels(ctx context.Context, languages []string) ([]int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select l.id from labels l
		where l.merged_into is null and exists (
			select 1 from unnest($1::text[]) lang
			where not exists (select 1 from label_translations t where t.label_id = l.id and t.language = lang)
		) order by l.id`, languages)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}

	return ids, rows.Err()
}

// DeleteLabelTranslation removes the label's translation into the
// language, so that the translation job writes it again.
func (s *Store) DeleteLabelTranslation(ctx context.Context, id int64, language string) error {
	_, err := s.exec(ctx, `delete from label_translations where label_id = $1 and language = $2`, id, language)

	return err
}
