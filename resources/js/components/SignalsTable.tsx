import { Chip, DataTable } from '@ds';
import type { ReactNode } from 'react';

import type { Signals } from '../types/eval';

export interface SignalsColumn {
    /** Column heading: a scorer, "Expected" or a run. */
    label: string;
    signals: Signals | null;
    /** Confidence per rubric question, 0 to 1, shown under each value. */
    confidences?: Record<string, number>;
}

const scoreRows = [
    { key: 'facts_density', label: 'Facts: density' },
    { key: 'facts_sourcing', label: 'Facts: sourcing' },
    { key: 'hype', label: 'Hype' },
    { key: 'ai_likelihood', label: 'AI likelihood' },
] as const;

function value(main: ReactNode, confidence?: number): ReactNode {
    if (confidence === undefined) {
        return main;
    }

    return (
        <span className="app-lines">
            <span>{main}</span>
            <span className="meta ng-muted">{Math.round(confidence * 100)} % sure</span>
        </span>
    );
}

/**
 * Rubric values side by side, a column per scorer or run: the three scores and
 * AI likelihood (1 to 100), AI disclosed, type and labels. Missing values show "–".
 */
export function SignalsTable({ columns }: { columns: SignalsColumn[] }) {
    const keyOf = (i: number) => `c${i}`;
    const row = (label: string, cell: (column: SignalsColumn) => ReactNode) => {
        const cells: Record<string, ReactNode> = { field: label };
        columns.forEach((column, i) => {
            cells[keyOf(i)] = column.signals ? cell(column) : '–';
        });
        return cells;
    };

    const rows = [
        ...scoreRows.map(({ key, label }) => row(label, (c) => value(c.signals?.[key] ?? '–', c.confidences?.[key]))),
        row('AI disclosed', (c) =>
            value(
                c.signals?.ai_disclosed === null ? '–' : c.signals?.ai_disclosed ? 'Yes' : 'No',
                c.confidences?.ai_disclosed,
            ),
        ),
        row('Type', (c) => value(c.signals?.type || '–', c.confidences?.type)),
        row('Labels', (c) =>
            c.signals?.labels.length ? (
                <span className="app-chips">
                    {c.signals.labels.map((label) => (
                        <Chip key={label}>{label}</Chip>
                    ))}
                </span>
            ) : (
                'None'
            ),
        ),
    ];

    return (
        <DataTable
            columns={[
                { key: 'field', label: 'Rubric', width: 22 },
                ...columns.map((column, i) => ({ key: keyOf(i), label: column.label })),
            ]}
            rows={rows}
        />
    );
}
