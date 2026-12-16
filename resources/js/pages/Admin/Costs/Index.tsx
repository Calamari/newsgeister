import { Card, DataTable, PageHeader, StatTile } from '@ds';

import { AdminShell } from '../../../components/AdminShell';
import { CardHeading, Lines, Row } from '../../../components/Layout';
import { Notice } from '../../../components/Notice';
import { PeriodBars } from '../../../components/PeriodBars';
import { useFormat } from '../../../lib/format';
import { useTexts } from '../../../lib/i18n';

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

const texts = {
    en: {
        day: 'Day',
        task: 'Task',
        model: 'Model',
        calls: 'Calls',
        errors: 'Errors',
        tokens: 'Tokens in / out',
        cost: 'Cost',
        latency: 'p95 latency',
        noPrice: 'no price',
        unpriced: (n: number) => `${n} unpriced`,
        cache: (read: string, written: string) => `cache ${read} read, ${written} written`,
        title: 'Costs',
        subtitle: (days: number) => `Model calls in the last ${days} days, per day, task and model`,
        off: (provider: string, reason: string) => `${provider} is switched off: ${reason}. Its tasks are skipped.`,
        someUnpriced: 'some calls have no price',
        lastDays: (days: number) => `last ${days} days`,
        failed: 'failed attempts, retries included',
        perDay: 'Calls per day',
        line: (label: string, calls: number, errors: number) => `${label}: ${calls} calls, ${errors} errors`,
        sum: (calls: number, errors: number, n: number) =>
            `${calls} calls and ${errors} errors in ${n} ${n === 1 ? 'day' : 'days'}. Point at a day for its numbers.`,
        errorCount: (n: number) => `${n} errors`,
        none: 'No model calls yet.',
    },
    de: {
        day: 'Tag',
        task: 'Aufgabe',
        model: 'Modell',
        calls: 'Aufrufe',
        errors: 'Fehler',
        tokens: 'Tokens ein / aus',
        cost: 'Kosten',
        latency: 'p95-Latenz',
        noPrice: 'kein Preis',
        unpriced: (n: number) => `${n} ohne Preis`,
        cache: (read: string, written: string) => `Cache: ${read} gelesen, ${written} geschrieben`,
        title: 'Kosten',
        subtitle: (days: number) => `Modellaufrufe der letzten ${days} Tage, nach Tag, Aufgabe und Modell`,
        off: (provider: string, reason: string) =>
            `${provider} ist abgeschaltet: ${reason}. Seine Aufgaben werden übersprungen.`,
        someUnpriced: 'manche Aufrufe haben keinen Preis',
        lastDays: (days: number) => `letzte ${days} Tage`,
        failed: 'fehlgeschlagene Versuche, Wiederholungen eingeschlossen',
        perDay: 'Aufrufe pro Tag',
        line: (label: string, calls: number, errors: number) => `${label}: ${calls} Aufrufe, ${errors} Fehler`,
        sum: (calls: number, errors: number, n: number) =>
            `${calls} Aufrufe und ${errors} Fehler in ${n} ${n === 1 ? 'Tag' : 'Tagen'}. Zeig auf einen Tag, um die Zahlen zu sehen.`,
        errorCount: (n: number) => `${n} Fehler`,
        none: 'Noch keine Modellaufrufe.',
    },
};

export default function Index({ rows, days, disabled }: Props) {
    const t = useTexts(texts);
    const format = useFormat();
    const number = format.number;
    const dollars = (n: number) => format.dollars(n, n < 1 ? 4 : 2);
    const columns = [
        { key: 'day', label: t.day },
        { key: 'task', label: t.task },
        { key: 'model', label: t.model, width: 22 },
        { key: 'calls', label: t.calls, align: 'right' as const },
        { key: 'errors', label: t.errors, align: 'right' as const },
        { key: 'tokens', label: t.tokens, align: 'right' as const },
        { key: 'cost', label: t.cost, align: 'right' as const },
        { key: 'latency', label: t.latency, align: 'right' as const },
    ];
    const cost = (row: CostRow) => {
        if (row.cost === null) {
            return t.noPrice;
        }
        return row.unpriced > 0 ? `${dollars(row.cost)} + ${t.unpriced(row.unpriced)}` : dollars(row.cost);
    };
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
                    <span className="meta ng-muted">
                        {t.cache(number(r.cacheReadTokens), number(r.cacheWriteTokens))}
                    </span>
                )}
            </Lines>
        ),
        cost: cost(r),
        latency: `${number(r.p95LatencyMs)} ms`,
    }));

    return (
        <AdminShell title={t.title}>
            <PageHeader title={t.title} subtitle={t.subtitle(days)} />
            {Object.entries(disabled).map(([provider, reason]) => (
                <Notice key={provider} status="warn">
                    {t.off(provider, reason)}
                </Notice>
            ))}
            <Row>
                <StatTile label={t.cost} value={dollars(total)} note={unpriced ? t.someUnpriced : t.lastDays(days)} />
                <StatTile label={t.calls} value={number(calls)} note={t.lastDays(days)} />
                <StatTile label={t.errors} value={number(errors)} note={t.failed} />
            </Row>
            {perDay.size > 0 && (
                <Card>
                    <CardHeading>{t.perDay}</CardHeading>
                    <PeriodBars
                        bars={Array.from(perDay, ([start, d]) => ({
                            start,
                            arrived: d.total,
                            read: d.part,
                        }))}
                        unit="day"
                        words={{
                            total: t.calls,
                            part: t.errors,
                            line: t.line,
                            sum: t.sum,
                            partCount: t.errorCount,
                        }}
                    />
                </Card>
            )}
            <Card padding="none">
                {rows.length > 0 ? (
                    <DataTable columns={columns} rows={tableRows} minWidth={960} />
                ) : (
                    <p className="app-empty body">{t.none}</p>
                )}
            </Card>
        </AdminShell>
    );
}
