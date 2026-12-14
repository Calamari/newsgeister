import { Checkbox, SelectField } from '@ds';
import type { InertiaForm } from '@inertiajs/react';

import { TextInput } from './TextInput';
import { useTexts } from '../lib/i18n';
import type { ExpanderSummary, SourceOption } from '../types/admin';

const texts = {
    en: {
        name: 'Name',
        nameHint: 'For admins only, such as “TLDR issues”.',
        pattern: 'Pages',
        patternExample: 'tldr.tech/tech/',
        patternHint:
            'The addresses it reads, host first: tldr.tech/tech/ matches every page under it, * stands for any text and a final $ ends the match.',
        input: 'Reads',
        page: 'The fetched page (the issue on the web)',
        entry: 'The feed entry (when the feed already carries the links)',
        sameSite: 'Keep links to the digest’s own site',
        sameSiteNote: 'Off: links to the digest’s own site (its archive, sign-up, sponsors) are dropped.',
        sources: 'Only for these sources',
        sourcesNote: 'None ticked: any source whose pages match.',
        add: 'Add another source',
        pick: 'Pick a source',
    },
    de: {
        name: 'Name',
        nameHint: 'Nur für Admins, etwa „TLDR-Ausgaben“.',
        pattern: 'Seiten',
        patternExample: 'tldr.tech/tech/',
        patternHint:
            'Die Adressen, die er liest, Host zuerst: tldr.tech/tech/ passt auf jede Seite darunter, * steht für beliebigen Text und ein $ am Ende beendet den Treffer.',
        input: 'Liest',
        page: 'Die abgerufene Seite (die Ausgabe im Web)',
        entry: 'Den Feed-Eintrag (wenn der Feed die Links schon enthält)',
        sameSite: 'Links auf die eigene Website des Digests behalten',
        sameSiteNote: 'Aus: Links auf die eigene Website des Digests (Archiv, Anmeldung, Sponsoren) fallen weg.',
        sources: 'Nur für diese Quellen',
        sourcesNote: 'Keine angehakt: jede Quelle, deren Seiten passen.',
        add: 'Weitere Quelle hinzufügen',
        pick: 'Quelle wählen',
    },
};

export interface SettingsData {
    name: string;
    url_pattern: string;
    sources: number[];
    input: 'page' | 'entry';
    allow_same_site: boolean;
}

export function emptySettings(): SettingsData {
    return { name: '', url_pattern: '', sources: [], input: 'page', allow_same_site: false };
}

export function settingsOf(expander: ExpanderSummary): SettingsData {
    return {
        name: expander.name,
        url_pattern: expander.urlPattern,
        sources: expander.sourceIds,
        input: expander.input,
        allow_same_site: expander.allowSameSite,
    };
}

/** An expander's fields beside its script, for the new-expander form and the Script tab. */
export function ExpanderSettingsFields({
    form,
    sources,
}: {
    form: InertiaForm<SettingsData>;
    sources: SourceOption[];
}) {
    const t = useTexts(texts);
    const listed = sources.filter((s) => s.isDigest || form.data.sources.includes(s.id));
    const others = sources.filter((s) => !s.isDigest && !form.data.sources.includes(s.id));
    const toggle = (id: number, on: boolean) =>
        form.setData('sources', on ? [...form.data.sources, id] : form.data.sources.filter((s) => s !== id));

    return (
        <>
            <TextInput
                label={t.name}
                hint={t.nameHint}
                value={form.data.name}
                onChange={(e) => form.setData('name', e.target.value)}
                error={form.errors.name}
                maxLength={100}
                required
            />
            <TextInput
                label={t.pattern}
                hint={t.patternHint}
                value={form.data.url_pattern}
                onChange={(e) => form.setData('url_pattern', e.target.value)}
                error={form.errors.url_pattern}
                placeholder={t.patternExample}
                maxLength={500}
                required
            />
            <SelectField
                label={t.input}
                value={form.data.input}
                onChange={(e) => form.setData('input', e.target.value as SettingsData['input'])}
                options={[
                    { value: 'page', label: t.page },
                    { value: 'entry', label: t.entry },
                ]}
            />
            <Checkbox
                label={t.sameSite}
                description={t.sameSiteNote}
                checked={form.data.allow_same_site}
                onChange={(e) => form.setData('allow_same_site', e.target.checked)}
            />
            <fieldset className="app-fieldset">
                <legend className="label">{t.sources}</legend>
                <p className="meta ng-muted">{t.sourcesNote}</p>
                {listed.map((s) => (
                    <Checkbox
                        key={s.id}
                        label={s.title}
                        checked={form.data.sources.includes(s.id)}
                        onChange={(e) => toggle(s.id, e.target.checked)}
                    />
                ))}
                {others.length > 0 && (
                    <SelectField
                        label={t.add}
                        value=""
                        onChange={(e) => e.target.value && toggle(Number(e.target.value), true)}
                        options={[
                            { value: '', label: t.pick },
                            ...others.map((s) => ({ value: String(s.id), label: s.title })),
                        ]}
                    />
                )}
                {form.errors.sources && (
                    <p className="meta" role="alert">
                        {form.errors.sources}
                    </p>
                )}
            </fieldset>
        </>
    );
}
