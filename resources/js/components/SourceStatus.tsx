import { Chip, StatusBadge } from '@ds';

import { useTexts } from '../lib/i18n';
import type { ExpanderHealth, Health, ItemState } from '../types/admin';

const texts = {
    en: {
        health: { ok: 'Healthy', failing: 'Failing', paused: 'Paused', layout_changed: 'Layout changed' } as Record<
            Health,
            string
        >,
        pending: {
            discovered: 'Discovered',
            fetched: 'Fetched',
            extracted: 'Extracted',
            enriched: 'Enriched',
            duplicate: 'Duplicate',
            skipped: 'No text',
            expanded: 'Expanded',
        } as Partial<Record<ItemState, string>>,
        ready: 'Ready',
        failed: 'Failed',
    },
    de: {
        health: { ok: 'Läuft', failing: 'Fehler', paused: 'Pausiert', layout_changed: 'Layout geändert' } as Record<
            Health,
            string
        >,
        pending: {
            discovered: 'Gefunden',
            fetched: 'Abgerufen',
            extracted: 'Extrahiert',
            enriched: 'Angereichert',
            duplicate: 'Duplikat',
            skipped: 'Kein Text',
            expanded: 'Aufgeteilt',
        } as Partial<Record<ItemState, string>>,
        ready: 'Fertig',
        failed: 'Fehlgeschlagen',
    },
};

/** A source's health as a `StatusBadge`: Healthy, or a warning with its word. */
export function HealthStatus({ value }: { value: Health }) {
    const t = useTexts(texts);

    return <StatusBadge status={value === 'ok' ? 'ok' : 'warn'}>{t.health[value]}</StatusBadge>;
}

/** An item's state: Ready and Failed as a `StatusBadge`, the steps in between, Duplicate and No text (skipped) as a neutral `Chip`. */
export function ItemStatus({ value }: { value: ItemState }) {
    const t = useTexts(texts);
    if (value === 'ready') {
        return <StatusBadge status="ok">{t.ready}</StatusBadge>;
    }
    if (value === 'failed') {
        return <StatusBadge status="warn">{t.failed}</StatusBadge>;
    }

    return <Chip>{t.pending[value]}</Chip>;
}

const expanderTexts = {
    en: { ok: 'Healthy', failing: 'Failing', empty: 'Keeps nothing' } as Record<ExpanderHealth, string>,
    de: { ok: 'Läuft', failing: 'Fehler', empty: 'Behält nichts' } as Record<ExpanderHealth, string>,
};

/** An expander's health as a `StatusBadge`: Healthy, or a warning (failing, or keeping no link: the layout probably changed). */
export function ExpanderStatus({ value }: { value: ExpanderHealth }) {
    const t = useTexts(expanderTexts);

    return <StatusBadge status={value === 'ok' ? 'ok' : 'warn'}>{t[value]}</StatusBadge>;
}
