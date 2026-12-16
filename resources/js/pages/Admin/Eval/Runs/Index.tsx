import { Button, Card, DataTable, PageHeader, SelectField } from '@ds';
import { Form } from '@inertiajs/react';

import { AdminShell } from '../../../../components/AdminShell';
import { CardHeading, Lines } from '../../../../components/Layout';
import { SignalsTable } from '../../../../components/SignalsTable';
import { useFormat } from '../../../../lib/format';
import { useTexts } from '../../../../lib/i18n';
import type { EvalRun, RunMetrics, RunResult } from '../../../../types/eval';

const texts = {
    en: {
        fields: {
            facts_density: 'Facts: density',
            facts_sourcing: 'Facts: sourcing',
            hype: 'Hype',
            ai_likelihood: 'AI likelihood',
        },
        unknown: 'unknown',
        scoredOf: (scored: number, of: number) => `${scored} of ${of}`,
        entriesScored: 'Entries scored',
        meanError: (label: string) => `${label}: mean error`,
        within: (label: string) => `${label}: within ±10`,
        disclosed: 'AI disclosed: accuracy',
        typeAccuracy: 'Type: accuracy',
        label: (label: string) => `Label ${label}: P / R / F1`,
        cost: 'Cost',
        latency: 'Latency p50 / p95',
        rubric: (version: string) => `rubric ${version}`,
        title: 'Eval runs',
        subtitle: 'Each run scores an eval split with one scorer. Compare two side by side.',
        compare: 'Compare',
        first: 'First run',
        second: 'Second run',
        metric: 'Metric',
        perEntry: 'Per entry',
        expected: 'Expected',
        run: 'Run',
        scored: 'Scored',
        factsError: 'Facts density error',
        hypeError: 'Hype error',
        typeAccuracyColumn: 'Type accuracy',
        p95: 'p95 latency',
        none: 'No runs yet. Start one with make eval SCORER=laya-multilingual SPLIT=dev.',
    },
    de: {
        fields: {
            facts_density: 'Fakten: Dichte',
            facts_sourcing: 'Fakten: Belege',
            hype: 'Hype',
            ai_likelihood: 'KI-Wahrscheinlichkeit',
        },
        unknown: 'unbekannt',
        scoredOf: (scored: number, of: number) => `${scored} von ${of}`,
        entriesScored: 'Bewertete Einträge',
        meanError: (label: string) => `${label}: mittlerer Fehler`,
        within: (label: string) => `${label}: innerhalb ±10`,
        disclosed: 'KI offengelegt: Genauigkeit',
        typeAccuracy: 'Typ: Genauigkeit',
        label: (label: string) => `Label ${label}: P / R / F1`,
        cost: 'Kosten',
        latency: 'Latenz p50 / p95',
        rubric: (version: string) => `Rubrik ${version}`,
        title: 'Eval-Läufe',
        subtitle: 'Jeder Lauf bewertet einen Eval-Split mit einem Scorer. Vergleiche zwei nebeneinander.',
        compare: 'Vergleichen',
        first: 'Erster Lauf',
        second: 'Zweiter Lauf',
        metric: 'Kennzahl',
        perEntry: 'Pro Eintrag',
        expected: 'Erwartet',
        run: 'Lauf',
        scored: 'Bewertet',
        factsError: 'Fehler Faktendichte',
        hypeError: 'Fehler Hype',
        typeAccuracyColumn: 'Genauigkeit Typ',
        p95: 'p95-Latenz',
        none: 'Noch keine Läufe. Starte einen mit make eval SCORER=laya-multilingual SPLIT=dev.',
    },
};

type Texts = (typeof texts)['en'];

interface ComparedRun extends EvalRun {
    results: RunResult[];
}

interface Props {
    runs: EvalRun[];
    compared: ComparedRun[];
    now: string;
}

const scoreFields = ['facts_density', 'facts_sourcing', 'hype', 'ai_likelihood'] as const;

type Show = (v: number | null | undefined) => string;

function runLabel(run: EvalRun) {
    return `#${run.id} ${run.scorer} · ${run.split}`;
}

/** Metric rows with a column per run. */
function metricRows(
    runs: EvalRun[],
    t: Texts,
    dollars: (v: number | null) => string,
    ms: (v: number | null) => string,
    fixed: Show,
    pct: Show,
) {
    const row = (metric: string, cell: (m: RunMetrics, run: EvalRun) => string) => {
        const cells: Record<string, string> = { metric };
        for (const run of runs) {
            cells[`r${run.id}`] = cell(run.metrics, run);
        }
        return cells;
    };
    const labels = Object.keys(runs[0]?.metrics.labels ?? {}).sort();

    return [
        row(t.entriesScored, (m) => t.scoredOf(m.entries - m.errors, m.entries)),
        ...scoreFields.flatMap((key) => [
            row(t.meanError(t.fields[key]), (m) => fixed(m.scores[key]?.mae)),
            row(t.within(t.fields[key]), (m) => pct(m.scores[key]?.within10)),
        ]),
        row(t.disclosed, (m) => pct(m.ai_disclosed_accuracy)),
        row(t.typeAccuracy, (m) => pct(m.type_accuracy)),
        ...labels.map((label) =>
            row(t.label(label), (m) => {
                const l = m.labels[label];
                return l ? `${pct(l.precision)} / ${pct(l.recall)} / ${pct(l.f1)}` : '–';
            }),
        ),
        row(t.cost, (_, run) => dollars(run.cost)),
        row(t.latency, (_, run) => `${ms(run.p50LatencyMs)} / ${ms(run.p95LatencyMs)}`),
    ];
}

export default function Index({ runs, compared, now }: Props) {
    const t = useTexts(texts);
    const format = useFormat();
    const dollars = (v: number | null) => (v === null ? t.unknown : format.dollars(v, 4));
    const fixed: Show = (v) => (v === null || v === undefined ? '–' : format.number(v, 1));
    const pct: Show = (v) => (v === null || v === undefined ? '–' : format.percent(v));
    const ms = (v: number | null) => (v === null ? '–' : `${format.number(v)} ms`);
    const options = runs.map((run) => ({
        value: String(run.id),
        label: runLabel(run),
    }));

    const runRows = runs.map((run) => ({
        run: (
            <Lines>
                <span>{runLabel(run)}</span>
                <span className="meta ng-muted">
                    {[run.model, t.rubric(run.rubricVersion), format.fromNow(run.createdAt, now)]
                        .filter(Boolean)
                        .join(' · ')}
                </span>
            </Lines>
        ),
        entries: t.scoredOf(run.entries - run.errors, run.entries),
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
        <AdminShell title={t.title}>
            <PageHeader title={t.title} subtitle={t.subtitle} />
            <Card>
                <CardHeading>{t.compare}</CardHeading>
                <Form action="/admin/eval/runs" method="get">
                    <div className="app-searchrow">
                        <SelectField
                            name="a"
                            label={t.first}
                            options={options}
                            defaultValue={String(compared[0]?.id ?? runs[0]?.id ?? '')}
                        />
                        <SelectField
                            name="b"
                            label={t.second}
                            options={options}
                            defaultValue={String(compared[1]?.id ?? runs[1]?.id ?? '')}
                        />
                        <Button type="submit" disabled={runs.length === 0}>
                            {t.compare}
                        </Button>
                    </div>
                </Form>
            </Card>

            {compared.length > 0 && (
                <>
                    <Card padding="none">
                        <DataTable
                            columns={[
                                { key: 'metric', label: t.metric, width: 34 },
                                ...compared.map((run) => ({
                                    key: `r${run.id}`,
                                    label: runLabel(run),
                                    align: 'right' as const,
                                })),
                            ]}
                            rows={metricRows(compared, t, dollars, ms, fixed, pct)}
                        />
                    </Card>
                    <CardHeading>{t.perEntry}</CardHeading>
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
                                        { label: t.expected, signals: first?.expected ?? null },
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
                            { key: 'run', label: t.run, width: 34 },
                            { key: 'entries', label: t.scored, align: 'right' },
                            { key: 'facts', label: t.factsError, align: 'right' },
                            { key: 'hype', label: t.hypeError, align: 'right' },
                            { key: 'type', label: t.typeAccuracyColumn, align: 'right' },
                            { key: 'cost', label: t.cost, align: 'right' },
                            { key: 'latency', label: t.p95, align: 'right' },
                        ]}
                        rows={runRows}
                        minWidth={880}
                    />
                ) : (
                    <p className="app-empty body">{t.none}</p>
                )}
            </Card>
        </AdminShell>
    );
}
