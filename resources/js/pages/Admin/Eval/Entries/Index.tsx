import { Button, Card, Chip, DataTable, PageHeader, SelectField } from '@ds';
import { Form, router } from '@inertiajs/react';

import { AdminShell } from '../../../../components/AdminShell';
import { Lines } from '../../../../components/Layout';
import { TextLink } from '../../../../components/TextLink';
import { useTexts } from '../../../../lib/i18n';
import type { EvalEntry } from '../../../../types/eval';

const texts = {
    en: {
        entry: 'Entry',
        split: 'Split',
        origin: 'Origin',
        values: 'Facts · Hype · AI',
        type: 'Type',
        actions: 'Actions',
        rubric: (version: string) => `rubric ${version}`,
        by: (who: string) => `by ${who}`,
        confirmDelete: (id: number) => `Delete eval entry #${id}?`,
        delete: 'Delete',
        title: 'Eval entries',
        count: (n: number) => (n === 1 ? '1 entry' : `${n} entries`),
        page: (page: number, of: number) => ` · page ${page} of ${of}`,
        previous: 'Previous page',
        next: 'Next page',
        back: 'Back to the candidates',
        devAndTest: 'Dev and test',
        dev: 'Dev',
        test: 'Test',
        everyOrigin: 'Every origin',
        rubricLabel: 'Rubric',
        everyVersion: 'Every version',
        current: (version: string) => `${version} (current)`,
        none: 'No entries match. Score articles from the candidate lists to add some.',
    },
    de: {
        entry: 'Eintrag',
        split: 'Split',
        origin: 'Herkunft',
        values: 'Fakten · Hype · KI',
        type: 'Typ',
        actions: 'Aktionen',
        rubric: (version: string) => `Rubrik ${version}`,
        by: (who: string) => `von ${who}`,
        confirmDelete: (id: number) => `Eval-Eintrag #${id} löschen?`,
        delete: 'Löschen',
        title: 'Eval-Einträge',
        count: (n: number) => (n === 1 ? '1 Eintrag' : `${n} Einträge`),
        page: (page: number, of: number) => ` · Seite ${page} von ${of}`,
        previous: 'Vorherige Seite',
        next: 'Nächste Seite',
        back: 'Zurück zu den Kandidaten',
        devAndTest: 'Dev und Test',
        dev: 'Dev',
        test: 'Test',
        everyOrigin: 'Jede Herkunft',
        rubricLabel: 'Rubrik',
        everyVersion: 'Jede Version',
        current: (version: string) => `${version} (aktuell)`,
        none: 'Keine Einträge passen. Bewerte Artikel aus den Kandidatenlisten, um welche hinzuzufügen.',
    },
};

interface Filter {
    split: string;
    origin: string;
    rubricVersion: string;
}

interface Page<T> {
    data: T[];
    total: number;
    current_page: number;
    last_page: number;
    prev_page_url: string | null;
    next_page_url: string | null;
}

interface Props {
    entries: Page<EvalEntry>;
    filter: Filter;
    origins: string[];
    rubricVersion: string;
}

export default function Index({ entries, filter, origins, rubricVersion }: Props) {
    const t = useTexts(texts);
    const columns = [
        { key: 'entry', label: t.entry, width: 40 },
        { key: 'split', label: t.split },
        { key: 'origin', label: t.origin },
        { key: 'values', label: t.values },
        { key: 'type', label: t.type },
        { key: 'actions', label: t.actions, align: 'right' as const },
    ];
    const apply = (change: Partial<Filter>) => {
        const next = { ...filter, ...change };
        router.get('/admin/eval/entries', Object.fromEntries(Object.entries(next).filter(([, v]) => v !== '')), {
            preserveScroll: true,
        });
    };

    const rows = entries.data.map((e) => {
        const facts =
            e.expected.facts_density !== null && e.expected.facts_sourcing !== null
                ? Math.round((e.expected.facts_density + e.expected.facts_sourcing) / 2)
                : '–';

        return {
            entry: (
                <Lines>
                    <TextLink href={`/admin/eval/entries/${e.id}/edit`}>
                        #{e.id} {e.title}
                    </TextLink>
                    <span className="meta ng-muted">
                        {[e.sourceTitle, t.rubric(e.rubricVersion), e.labelledBy && t.by(e.labelledBy), e.notes]
                            .filter(Boolean)
                            .join(' · ')}
                    </span>
                </Lines>
            ),
            split: <Chip>{e.split}</Chip>,
            origin: e.origin.replace('_', ' '),
            values: `${facts} · ${e.expected.hype ?? '–'} · ${e.expected.ai_likelihood ?? '–'}`,
            type: e.expected.type || '–',
            actions: (
                <Form
                    action={`/admin/eval/entries/${e.id}`}
                    method="delete"
                    onBefore={() => confirm(t.confirmDelete(e.id))}
                >
                    {({ processing }) => (
                        <Button type="submit" size="sm" icon="trash" disabled={processing}>
                            {t.delete}
                        </Button>
                    )}
                </Form>
            ),
        };
    });

    return (
        <AdminShell title={t.title}>
            <PageHeader
                title={t.title}
                subtitle={
                    <>
                        {t.count(entries.total)}
                        {entries.last_page > 1 && t.page(entries.current_page, entries.last_page)}
                        {entries.prev_page_url && (
                            <>
                                {' · '}
                                <TextLink href={entries.prev_page_url}>{t.previous}</TextLink>
                            </>
                        )}
                        {entries.next_page_url && (
                            <>
                                {' · '}
                                <TextLink href={entries.next_page_url}>{t.next}</TextLink>
                            </>
                        )}
                        {' · '}
                        <TextLink href="/admin/eval">{t.back}</TextLink>
                    </>
                }
            />
            <Card>
                <div className="app-fields">
                    <SelectField
                        label={t.split}
                        value={filter.split || ''}
                        onChange={(e) => apply({ split: e.target.value })}
                        options={[
                            { value: '', label: t.devAndTest },
                            { value: 'dev', label: t.dev },
                            { value: 'test', label: t.test },
                        ]}
                    />
                    <SelectField
                        label={t.origin}
                        value={filter.origin || ''}
                        onChange={(e) => apply({ origin: e.target.value })}
                        options={[
                            { value: '', label: t.everyOrigin },
                            ...origins.map((o) => ({ value: o, label: o.replace('_', ' ') })),
                        ]}
                    />
                    <SelectField
                        label={t.rubricLabel}
                        value={filter.rubricVersion || ''}
                        onChange={(e) => apply({ rubricVersion: e.target.value })}
                        options={[
                            { value: '', label: t.everyVersion },
                            { value: rubricVersion, label: t.current(rubricVersion) },
                        ]}
                    />
                </div>
            </Card>
            <Card padding="none">
                {entries.data.length > 0 ? (
                    <DataTable columns={columns} rows={rows} minWidth={880} />
                ) : (
                    <p className="app-empty body">{t.none}</p>
                )}
            </Card>
        </AdminShell>
    );
}
