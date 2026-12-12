import { Card, DailyBars, DataTable, PageHeader, StatTile } from '@ds';

import { AdminShell } from '../../../components/AdminShell';
import { CardHeading, Lines, Row } from '../../../components/Layout';
import { Notice } from '../../../components/Notice';

interface CostRow {
    day: string;
    task: string;
    provider: string;
    model: string;
    calls: number;
    errors: number;
    inputTokens: number;
    cacheReadTokens: number;
    cacheWriteTokens: number;
    outputTokens: number;
    cost: number | null;
    unpriced: number;
    p95LatencyMs: number;
}

interface Props {
    rows: CostRow[];
    days: number;
    /** Providers that are switched off, with the reason. */
    disabled: Record<string, string>;
}

const columns = [
    { key: 'day', label: 'Day' },
    { key: 'task', label: 'Task' },
    { key: 'model', label: 'Model', width: 22 },
    { key: 'calls', label: 'Calls', align: 'right' as const },
    { key: 'errors', label: 'Errors', align: 'right' as const },
    { key: 'tokens', label: 'Tokens in / out', align: 'right' as const },
    { key: 'cost', label: 'Cost', align: 'right' as const },
    { key: 'latency', label: 'p95 latency', align: 'right' as const },
];

const number = (n: number) => n.toLocaleString('en');
const dollars = (n: number) => `$${n.toFixed(n < 1 ? 4 : 2)}`;

function cost(row: CostRow) {
    if (row.cost === null) {
        return 'no price';
    }
    return row.unpriced > 0 ? `${dollars(row.cost)} + ${row.unpriced} unpriced` : dollars(row.cost);
}

export default function Index({ rows, days, disabled }: Props) {
    const total = rows.reduce((sum, r) => sum + (r.cost ?? 0), 0);
    const calls = rows.reduce((sum, r) => sum + r.calls, 0);
    const errors = rows.reduce((sum, r) => sum + r.errors, 0);
    // Only calls that used tokens without a known price; failed calls without tokens cost nothing.
    const unpriced = rows.some((r) => r.unpriced > 0);

    const perDay = new Map<string, { total: number; part: number }>();
    for (const r of [...rows].reverse()) {
        const day = perDay.get(r.day) ?? { total: 0, part: 0 };
        day.total += r.calls;
        day.part += r.errors;
        perDay.set(r.day, day);
    }

    const tableRows = rows.map((r) => ({
        day: r.day,
        task: r.task,
        model: (
            <Lines>
                <span>{r.model}</span>
                <span className="meta ng-muted">{r.provider}</span>
            </Lines>
        ),
        calls: number(r.calls),
        errors: number(r.errors),
        tokens: (
            <Lines>
                <span>{`${number(r.inputTokens)} / ${number(r.outputTokens)}`}</span>
                {r.cacheReadTokens + r.cacheWriteTokens > 0 && (
                    <span className="meta ng-muted">{`cache ${number(r.cacheReadTokens)} read, ${number(r.cacheWriteTokens)} written`}</span>
                )}
            </Lines>
        ),
        cost: cost(r),
        latency: `${number(r.p95LatencyMs)} ms`,
    }));

    return (
        <AdminShell title="Costs">
            <PageHeader title="Costs" subtitle={`Model calls in the last ${days} days, per day, task and model`} />
            {Object.entries(disabled).map(([provider, reason]) => (
                <Notice key={provider} status="warn">
                    {provider} is switched off: {reason}. Its tasks are skipped.
                </Notice>
            ))}
            <Row>
                <StatTile
                    label="Cost"
                    value={dollars(total)}
                    note={unpriced ? 'some calls have no price' : `last ${days} days`}
                />
                <StatTile label="Calls" value={number(calls)} note={`last ${days} days`} />
                <StatTile label="Errors" value={number(errors)} note="failed attempts, retries included" />
            </Row>
            {perDay.size > 0 && (
                <Card>
                    <CardHeading>Calls per day</CardHeading>
                    <DailyBars
                        days={Array.from(perDay, ([label, d]) => ({ label: label.slice(5), ...d }))}
                        totalLabel="Calls"
                        partLabel="Errors"
                    />
                </Card>
            )}
            <Card padding="none">
                {rows.length > 0 ? (
                    <DataTable columns={columns} rows={tableRows} minWidth={960} />
                ) : (
                    <p className="app-empty body">No model calls yet.</p>
                )}
            </Card>
        </AdminShell>
    );
}
