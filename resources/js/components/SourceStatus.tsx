import { Chip, StatusBadge } from '@ds';

import type { Health, ItemState } from '../types/admin';

const health: Record<Health, { status: 'ok' | 'warn'; label: string }> = {
    ok: { status: 'ok', label: 'Healthy' },
    failing: { status: 'warn', label: 'Failing' },
    paused: { status: 'warn', label: 'Paused' },
    layout_changed: { status: 'warn', label: 'Layout changed' },
};

/** A source's health as a `StatusBadge`: Healthy, or a warning with its word. */
export function HealthStatus({ value }: { value: Health }) {
    return <StatusBadge status={health[value].status}>{health[value].label}</StatusBadge>;
}

const pending: Partial<Record<ItemState, string>> = {
    discovered: 'Discovered',
    fetched: 'Fetched',
    extracted: 'Extracted',
    enriched: 'Enriched',
    duplicate: 'Duplicate',
    skipped: 'No text',
};

/** An item's state: Ready and Failed as a `StatusBadge`, the steps in between, Duplicate and No text (skipped) as a neutral `Chip`. */
export function ItemStatus({ value }: { value: ItemState }) {
    if (value === 'ready') {
        return <StatusBadge status="ok">Ready</StatusBadge>;
    }
    if (value === 'failed') {
        return <StatusBadge status="warn">Failed</StatusBadge>;
    }

    return <Chip>{pending[value]}</Chip>;
}
