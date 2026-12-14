import { Card, Checkbox } from '@ds';
import type { ReactNode } from 'react';

/** The design system's `Checkbox` in front of a table row, picking it for a bulk action; `label` names the row for screen readers only. */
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
        <Checkbox
            label={<span className="ng-sr">{label}</span>}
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
