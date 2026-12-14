import { Button, Checkbox, IconButton, TextField } from '@ds';
import { router } from '@inertiajs/react';
import { useState } from 'react';
import type { FormEvent } from 'react';

import { useFormat } from '../lib/format';
import { useTexts } from '../lib/i18n';
import type { RuleCount, RuleRow } from '../types/agent';

const texts = {
    en: {
        none: 'No rules yet. Tell the agent what is wrong with a story, and apply one of its proposals.',
        notRenamed: 'The rule could not be renamed.',
        confirmDelete: (name: string) => `Delete the rule “${name}”? Your stream no longer applies it.`,
        off: 'off',
        counting: 'counting…',
        name: 'Rule name',
        saveName: 'Save name',
        cancel: 'Cancel',
        made: (day: string) => `Made ${day}`,
        rename: 'Rename',
        deleteRule: (name: string) => `Delete the rule ${name}`,
    },
    de: {
        none: 'Noch keine Regeln. Sag dem Agenten, was an einem Artikel nicht stimmt, und übernimm einen seiner Vorschläge.',
        notRenamed: 'Die Regel konnte nicht umbenannt werden.',
        confirmDelete: (name: string) => `Die Regel „${name}“ löschen? Dein Stream wendet sie dann nicht mehr an.`,
        off: 'aus',
        counting: 'wird gezählt…',
        name: 'Name der Regel',
        saveName: 'Namen speichern',
        cancel: 'Abbrechen',
        made: (day: string) => `Erstellt am ${day}`,
        rename: 'Umbenennen',
        deleteRule: (name: string) => `Die Regel ${name} löschen`,
    },
};

interface Props {
    rules: RuleRow[];
    /** Undefined while the counts load. */
    counts?: Record<string, RuleCount>;
}

/**
 * Your rules: each rule a design system Checkbox row (on or off, effective
 * from the next stream request) with its explanation, when it was made,
 * what it would do on its own and what its labels wait for; rename and
 * delete beside it. Rules are made with the
 * agent; there is no editor beyond this.
 */
export function RuleList({ rules, counts }: Props) {
    const t = useTexts(texts);
    if (rules.length === 0) {
        return <p className="body ng-soft">{t.none}</p>;
    }

    return (
        <ul className="app-rules">
            {rules.map((rule) => (
                <RuleItem key={rule.id} rule={rule} count={counts?.[rule.id]} loading={counts === undefined} />
            ))}
        </ul>
    );
}

function RuleItem({ rule, count, loading }: { rule: RuleRow; count?: RuleCount; loading: boolean }) {
    const t = useTexts(texts);
    const format = useFormat();
    const [renaming, setRenaming] = useState(false);
    const [name, setName] = useState(rule.name);
    const [error, setError] = useState('');

    const toggle = () => router.patch(`/rules/${rule.id}`, { enabled: !rule.enabled }, { preserveScroll: true });
    const rename = (e: FormEvent) => {
        e.preventDefault();
        router.patch(
            `/rules/${rule.id}`,
            { name },
            {
                preserveScroll: true,
                onSuccess: () => {
                    setRenaming(false);
                    setError('');
                },
                onError: (errors) => setError(errors.name ?? t.notRenamed),
            },
        );
    };
    const remove = () => {
        if (window.confirm(t.confirmDelete(rule.name))) {
            router.delete(`/rules/${rule.id}`, { preserveScroll: true });
        }
    };

    let done = '';
    if (!rule.enabled) {
        done = ` · ${t.off}`;
    } else if (count) {
        done = ` · ${count.text}`;
    } else if (loading && !rule.status.startsWith('label ')) {
        done = ` · ${t.counting}`;
    }
    if (rule.enabled && rule.status) {
        done += ` · ${rule.status}`;
    }

    return (
        <li className="app-rule">
            {renaming ? (
                <form className="app-searchrow" onSubmit={rename}>
                    <TextField
                        label={t.name}
                        value={name}
                        maxLength={80}
                        onChange={(e) => setName(e.target.value)}
                        hint={error || undefined}
                    />
                    <Button type="submit" size="sm">
                        {t.saveName}
                    </Button>
                    <Button type="button" size="sm" onClick={() => setRenaming(false)}>
                        {t.cancel}
                    </Button>
                </form>
            ) : (
                <div className="app-rule__row">
                    <div className="app-lines">
                        <Checkbox
                            label={rule.name}
                            description={`${t.made(format.date(rule.createdAt, { day: 'numeric', month: 'long' }))}${done}`}
                            checked={rule.enabled}
                            onChange={toggle}
                        />
                        <p className="meta ng-muted app-rule__explanation">{rule.explanation}</p>
                    </div>
                    <div className="app-rule__actions">
                        <Button size="sm" onClick={() => setRenaming(true)}>
                            {t.rename}
                        </Button>
                        <IconButton icon="trash" label={t.deleteRule(rule.name)} variant="outline" onClick={remove} />
                    </div>
                </div>
            )}
        </li>
    );
}
