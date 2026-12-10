import { Button, Card, Chip, DataTable, PageHeader, SelectField } from '@ds';
import { Form, router } from '@inertiajs/react';

import { AdminShell } from '../../../../components/AdminShell';
import { Lines } from '../../../../components/Layout';
import { TextLink } from '../../../../components/TextLink';
import type { EvalEntry } from '../../../../types/eval';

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

const columns = [
    { key: 'entry', label: 'Entry', width: 40 },
    { key: 'split', label: 'Split' },
    { key: 'origin', label: 'Origin' },
    { key: 'values', label: 'Facts · Hype · AI' },
    { key: 'type', label: 'Type' },
    { key: 'actions', label: 'Actions', align: 'right' as const },
];

export default function Index({ entries, filter, origins, rubricVersion }: Props) {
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
                        {[e.sourceTitle, `rubric ${e.rubricVersion}`, e.labelledBy && `by ${e.labelledBy}`, e.notes]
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
                    onBefore={() => confirm(`Delete eval entry #${e.id}?`)}
                >
                    {({ processing }) => (
                        <Button type="submit" size="sm" icon="trash" disabled={processing}>
                            Delete
                        </Button>
                    )}
                </Form>
            ),
        };
    });

    return (
        <AdminShell title="Eval entries">
            <PageHeader
                title="Eval entries"
                subtitle={
                    <>
                        {entries.total === 1 ? '1 entry' : `${entries.total} entries`}
                        {entries.last_page > 1 && ` · page ${entries.current_page} of ${entries.last_page}`}
                        {entries.prev_page_url && (
                            <>
                                {' · '}
                                <TextLink href={entries.prev_page_url}>Previous page</TextLink>
                            </>
                        )}
                        {entries.next_page_url && (
                            <>
                                {' · '}
                                <TextLink href={entries.next_page_url}>Next page</TextLink>
                            </>
                        )}
                        {' · '}
                        <TextLink href="/admin/eval">Back to the candidates</TextLink>
                    </>
                }
            />
            <Card>
                <div className="app-fields">
                    <SelectField
                        label="Split"
                        value={filter.split || ''}
                        onChange={(e) => apply({ split: e.target.value })}
                        options={[
                            { value: '', label: 'Dev and test' },
                            { value: 'dev', label: 'Dev' },
                            { value: 'test', label: 'Test' },
                        ]}
                    />
                    <SelectField
                        label="Origin"
                        value={filter.origin || ''}
                        onChange={(e) => apply({ origin: e.target.value })}
                        options={[
                            { value: '', label: 'Every origin' },
                            ...origins.map((o) => ({ value: o, label: o.replace('_', ' ') })),
                        ]}
                    />
                    <SelectField
                        label="Rubric"
                        value={filter.rubricVersion || ''}
                        onChange={(e) => apply({ rubricVersion: e.target.value })}
                        options={[
                            { value: '', label: 'Every version' },
                            { value: rubricVersion, label: `${rubricVersion} (current)` },
                        ]}
                    />
                </div>
            </Card>
            <Card padding="none">
                {entries.data.length > 0 ? (
                    <DataTable columns={columns} rows={rows} minWidth={880} />
                ) : (
                    <p className="app-empty body">
                        No entries match. Score articles from the candidate lists to add some.
                    </p>
                )}
            </Card>
        </AdminShell>
    );
}
