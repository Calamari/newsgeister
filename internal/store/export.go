package store

import "context"

// ExportRows runs query, whose rows have one JSON column, and calls fn
// with each row's JSON in order (the data export streams them into its
// files without holding them all).
func (s *Store) ExportRows(ctx context.Context, query string, args []any, fn func(row []byte) error) error {
	rows, err := s.db(ctx).QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	var row []byte
	for rows.Next() {
		if err := rows.Scan(&row); err != nil {
			return err
		}
		if err := fn(row); err != nil {
			return err
		}
	}

	return rows.Err()
}
