import { Button, Card, DataTable, PageHeader, SelectField } from '@ds';
import { Form } from '@inertiajs/react';

import { AdminShell } from '../../../../components/AdminShell';
import { CardHeading, Lines } from '../../../../components/Layout';
import { SignalsTable } from '../../../../components/SignalsTable';
import { fromNow } from '../../../../lib/format';
import type { EvalRun, RunMetrics, RunResult } from '../../../../types/eval';

interface ComparedRun extends EvalRun {
    results: RunResult[];
}

interface Props {
    runs: EvalRun[];
    compared: ComparedRun[];
    now: string;
}

const scoreFields = [
    ['facts_density', 'Facts: density'],
    ['facts_sourcing', 'Facts: sourcing'],
    ['hype', 'Hype'],
    ['ai_likelihood', 'AI likelihood'],
] as const;

const fixed = (v: number | null | undefined) => (v === null || v === undefined ? '–' : v.toFixed(1));
const pct = (v: number | null | undefined) => (v === null || v === undefined ? '–' : `${Math.round(v * 100)} %`);
const dollars = (v: number | null) => (v === null ? 'unknown' : `$${v.toFixed(4)}`);
const ms = (v: number | null) => (v === null ? '–' : `${v.toLocaleString('en')} ms`);

function runLabel(run: EvalRun) {
    return `#${run.id} ${run.scorer} · ${run.split}`;
}

/** Metric rows with a column per run. */
function metricRows(runs: EvalRun[]) {
    const row = (metric: string, cell: (m: RunMetrics, run: EvalRun) => string) => {
        const cells: Record<string, string> = { metric };
        for (const run of runs) {
            cells[`r${run.id}`] = cell(run.metrics, run);
        }
        return cells;
    };
    const labels = Object.keys(runs[0]?.metrics.labels ?? {}).sort();

    return [
        row('Entries scored', (m) => `${m.entries - m.errors} of ${m.entries}`),
        ...scoreFields.flatMap(([key, label]) => [
            row(`${label}: mean error`, (m) => fixed(m.scores[key]?.mae)),
            row(`${label}: within ±10`, (m) => pct(m.scores[key]?.within10)),
        ]),
        row('AI disclosed: accuracy', (m) => pct(m.ai_disclosed_accuracy)),
        row('Type: accuracy', (m) => pct(m.type_accuracy)),
        ...labels.map((label) =>
            row(`Label ${label}: P / R / F1`, (m) => {
                const l = m.labels[label];
                return l ? `${pct(l.precision)} / ${pct(l.recall)} / ${pct(l.f1)}` : '–';
            }),
        ),
        row('Cost', (_, run) => dollars(run.cost)),
        row('Latency p50 / p95', (_, run) => `${ms(run.p50LatencyMs)} / ${ms(run.p95LatencyMs)}`),
    ];
}

export default function Index({ runs, compared, now }: Props) {
    const options = runs.map((run) => ({ value: String(run.id), label: runLabel(run) }));

    const runRows = runs.map((run) => ({
        run: (
            <Lines>
                <span>{runLabel(run)}</span>
                <span className="meta ng-muted">
                    {[run.model, `rubric ${run.rubricVersion}`, fromNow(run.createdAt, now)]
                        .filter(Boolean)
                        .join(' · ')}
                </span>
            </Lines>
        ),
        entries: `${run.entries - run.errors} of ${run.entries}`,
        facts: fixed(run.metrics.scores.facts_density?.mae),
        hype: fixed(run.metrics.scores.hype?.mae),
        type: pct(run.metrics.type_accuracy),
        cost: dollars(run.cost),
        latency: ms(run.p95LatencyMs),
    }));

    const entryIds = Array.from(
        new Set(compared.flatMap((run) => run.results.map((r) => r.entryId)).filter((id): id is number => id !== null)),
    ).sort((a, b) => a - b);

    return (
        <AdminShell title="Eval runs">
            <PageHeader
                title="Eval runs"
                subtitle="Each run scores an eval split with one scorer. Compare two side by side."
            />
            <Card>
                <CardHeading>Compare</CardHeading>
                <Form action="/admin/eval/runs" method="get">
                    <div className="app-searchrow">
                        <SelectField
                            name="a"
                            label="First run"
                            options={options}
                            defaultValue={String(compared[0]?.id ?? runs[0]?.id ?? '')}
                        />
                        <SelectField
                            name="b"
                            label="Second run"
                            options={options}
                            defaultValue={String(compared[1]?.id ?? runs[1]?.id ?? '')}
                        />
                        <Button type="submit" disabled={runs.length === 0}>
                            Compare
                        </Button>
                    </div>
                </Form>
            </Card>

            {compared.length > 0 && (
                <>
                    <Card padding="none">
                        <DataTable
                            columns={[
                                { key: 'metric', label: 'Metric', width: 34 },
                                ...compared.map((run) => ({
                                    key: `r${run.id}`,
                                    label: runLabel(run),
                                    align: 'right' as const,
                                })),
                            ]}
                            rows={metricRows(compared)}
                        />
                    </Card>
                    <CardHeading>Per entry</CardHeading>
                    {entryIds.map((id) => {
                        const results = compared.map((run) => run.results.find((r) => r.entryId === id));
                        const first = results.find((r) => r !== undefined);
                        return (
                            <Card key={id}>
                                <CardHeading as="h3">
                                    #{id} {first?.title}
                                </CardHeading>
                                <SignalsTable
                                    columns={[
                                        { label: 'Expected', signals: first?.expected ?? null },
                                        ...compared.map((run, i) => ({
                                            label: results[i]?.error
                                                ? `${runLabel(run)}: ${results[i]?.error}`
                                                : runLabel(run),
                                            signals: results[i]?.predicted ?? null,
                                        })),
                                    ]}
                                />
                            </Card>
                        );
                    })}
                </>
            )}

            <Card padding="none">
                {runs.length > 0 ? (
                    <DataTable
                        columns={[
                            { key: 'run', label: 'Run', width: 34 },
                            { key: 'entries', label: 'Scored', align: 'right' },
                            { key: 'facts', label: 'Facts density error', align: 'right' },
                            { key: 'hype', label: 'Hype error', align: 'right' },
                            { key: 'type', label: 'Type accuracy', align: 'right' },
                            { key: 'cost', label: 'Cost', align: 'right' },
                            { key: 'latency', label: 'p95 latency', align: 'right' },
                        ]}
                        rows={runRows}
                        minWidth={880}
                    />
                ) : (
                    <p className="app-empty body">
                        No runs yet. Start one with make eval SCORER=laya-multilingual SPLIT=dev.
                    </p>
                )}
            </Card>
        </AdminShell>
    );
}
