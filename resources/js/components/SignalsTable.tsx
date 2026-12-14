import { Chip, DataTable } from '@ds';
import type { ReactNode } from 'react';

import { useTexts } from '../lib/i18n';
import type { Signals } from '../types/eval';

const texts = {
    en: {
        scores: {
            facts_density: 'Facts: density',
            facts_sourcing: 'Facts: sourcing',
            hype: 'Hype',
            ai_likelihood: 'AI likelihood',
        },
        sure: (percent: number) => `${percent} % sure`,
        aiDisclosed: 'AI disclosed',
        yes: 'Yes',
        no: 'No',
        type: 'Type',
        labels: 'Labels',
        none: 'None',
        rubric: 'Rubric',
    },
    de: {
        scores: {
            facts_density: 'Fakten: Dichte',
            facts_sourcing: 'Fakten: Belege',
            hype: 'Hype',
            ai_likelihood: 'KI-Wahrscheinlichkeit',
        },
        sure: (percent: number) => `${percent} % sicher`,
        aiDisclosed: 'KI offengelegt',
        yes: 'Ja',
        no: 'Nein',
        type: 'Typ',
        labels: 'Labels',
        none: 'Keine',
        rubric: 'Rubrik',
    },
};

export interface SignalsColumn {
    /** Column heading: a scorer, "Expected" or a run. */
    label: string;
    signals: Signals | null;
    /** Confidence per rubric question, 0 to 1, shown under each value. */
    confidences?: Record<string, number>;
}

const scoreKeys = ['facts_density', 'facts_sourcing', 'hype', 'ai_likelihood'] as const;

/**
 * Rubric values side by side, a column per scorer or run: the three scores and
 * AI likelihood (1 to 100), AI disclosed, type and labels. Missing values show "–".
 */
export function SignalsTable({ columns }: { columns: SignalsColumn[] }) {
    const t = useTexts(texts);
    const value = (main: ReactNode, confidence?: number): ReactNode =>
        confidence === undefined ? (
            main
        ) : (
            <span className="app-lines">
                <span>{main}</span>
                <span className="meta ng-muted">{t.sure(Math.round(confidence * 100))}</span>
            </span>
        );
    const keyOf = (i: number) => `c${i}`;
    const row = (label: string, cell: (column: SignalsColumn) => ReactNode) => {
        const cells: Record<string, ReactNode> = { field: label };
        columns.forEach((column, i) => {
            cells[keyOf(i)] = column.signals ? cell(column) : '–';
        });
        return cells;
    };

    const rows = [
        ...scoreKeys.map((key) => row(t.scores[key], (c) => value(c.signals?.[key] ?? '–', c.confidences?.[key]))),
        row(t.aiDisclosed, (c) =>
            value(
                c.signals?.ai_disclosed === null ? '–' : c.signals?.ai_disclosed ? t.yes : t.no,
                c.confidences?.ai_disclosed,
            ),
        ),
        row(t.type, (c) => value(c.signals?.type || '–', c.confidences?.type)),
        row(t.labels, (c) =>
            c.signals?.labels.length ? (
                <span className="app-chips">
                    {c.signals.labels.map((label) => (
                        <Chip key={label}>{label}</Chip>
                    ))}
                </span>
            ) : (
                t.none
            ),
        ),
    ];

    return (
        <DataTable
            columns={[
                { key: 'field', label: t.rubric, width: 22 },
                ...columns.map((column, i) => ({ key: keyOf(i), label: column.label })),
            ]}
            rows={rows}
        />
    );
}
