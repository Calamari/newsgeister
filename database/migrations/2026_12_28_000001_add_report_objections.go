package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Phase 8a review fixes, moderation:
//
//   - report_objections: an objection per party (reporter, author) per
//     decision, in place of the one objection per report: both parties may
//     object (Art. 20 DSA), and a new decision (a reversal) can be objected
//     to again. reports.decision numbers a report's decisions (0 while
//     open). Objections already made move over, as made to decision 1.
func addReportObjections(ctx context.Context) error {
	for _, statement := range []string{
		`alter table reports add column decision integer not null default 0`,
		`update reports set decision = case when objection_outcome = 'reversed' then 2 else 1 end where status <> 'open'`,
		`create table report_objections (
			id bigserial primary key,
			report_id bigint not null references reports (id) on delete cascade,
			party text not null check (party in ('reporter', 'author')),
			decision integer not null,
			text text not null,
			created_at timestamp(0) without time zone not null,
			outcome text check (outcome in ('upheld', 'reversed', 'superseded')),
			decided_at timestamp(0) without time zone,
			decided_by bigint references users (id) on delete set null,
			unique (report_id, party, decision)
		)`,
		`create index report_objections_waiting_index on report_objections (created_at) where decided_at is null`,
		`create index report_objections_decided_by_index on report_objections (decided_by) where decided_by is not null`,
		`insert into report_objections (report_id, party, decision, text, created_at, outcome, decided_at, decided_by)
			select r.id, coalesce((select substr(e.kind, 10) from report_events e
					where e.report_id = r.id and e.kind in ('objected:reporter', 'objected:author') order by e.id desc limit 1),
				'reporter'), 1, coalesce(r.objection, ''), r.objected_at, r.objection_outcome, r.objection_decided_at,
				r.objection_decided_by
			from reports r where r.objected_at is not null`,
		`drop index if exists reports_objection_decided_by_index`,
		`drop index if exists reports_objected_index`,
		`alter table reports drop column objection, drop column objected_at, drop column objection_outcome,
			drop column objection_decided_at, drop column objection_decided_by`,
		`create index reports_open_index on reports (created_at) where status = 'open'`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
