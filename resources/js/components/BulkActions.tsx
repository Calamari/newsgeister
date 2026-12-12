import { Card, Checkbox } from '@ds';
import type { ReactNode } from 'react';

/** The checkbox in front of a table row that picks the row for a bulk action. `label` names the row for screen readers. */
export function RowCheck({
    label,
    checked,
    onChange,
}: {
    label: string;
    checked: boolean;
    onChange: (checked: boolean) => void;
}) {
    return (
        <input
            type="checkbox"
            className="app-rowcheck"
            aria-label={label}
            checked={checked}
            onChange={(event) => onChange(event.target.checked)}
        />
    );
}

interface BulkBarProps {
    /** How many rows are picked, said as "3 sources selected". */
    selected: string;
    /** Whether every row is picked; the Select all box ticks and unticks them all. */
    all: boolean;
    onAll: (checked: boolean) => void;
    /** The actions for the picked rows: `Button size="sm"`s. They show only once a row is picked. */
    children?: ReactNode;
    any: boolean;
}

/** The bar above a table with row checkboxes: Select all, how many are picked, and the bulk actions once any are. */
export function BulkBar({ selected, all, onAll, any, children }: BulkBarProps) {
    return (
        <Card padding="sm" className="app-bulkbar">
            <Checkbox label="Select all" checked={all} onChange={(event) => onAll(event.target.checked)} />
            {any && (
                <>
                    <span className="meta ng-muted">{selected}</span>
                    <div className="app-buttons">{children}</div>
                </>
            )}
        </Card>
    );
}
