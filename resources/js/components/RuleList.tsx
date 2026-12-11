import { Button, Checkbox, IconButton, TextField } from '@ds';
import { router } from '@inertiajs/react';
import { useState } from 'react';
import type { FormEvent } from 'react';

import type { RuleCount, RuleRow } from '../types/agent';

/** "2 December". */
export function madeOn(iso: string): string {
    return new Date(iso).toLocaleDateString('en-GB', { day: 'numeric', month: 'long' });
}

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
    if (rules.length === 0) {
        return (
            <p className="body ng-soft">
                No rules yet. Tell the agent what is wrong with a story, and apply one of its proposals.
            </p>
        );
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
                onError: (errors) => setError(errors.name ?? 'The rule could not be renamed.'),
            },
        );
    };
    const remove = () => {
        if (window.confirm(`Delete the rule “${rule.name}”? Your stream no longer applies it.`)) {
            router.delete(`/rules/${rule.id}`, { preserveScroll: true });
        }
    };

    let done = '';
    if (!rule.enabled) {
        done = ' · off';
    } else if (count) {
        done = ` · ${count.text}`;
    } else if (loading && !rule.status.startsWith('label ')) {
        done = ' · counting…';
    }
    if (rule.enabled && rule.status) {
        done += ` · ${rule.status}`;
    }

    return (
        <li className="app-rule">
            {renaming ? (
                <form className="app-searchrow" onSubmit={rename}>
                    <TextField
                        label="Rule name"
                        value={name}
                        maxLength={80}
                        onChange={(e) => setName(e.target.value)}
                        hint={error || undefined}
                    />
                    <Button type="submit" size="sm">
                        Save name
                    </Button>
                    <Button type="button" size="sm" onClick={() => setRenaming(false)}>
                        Cancel
                    </Button>
                </form>
            ) : (
                <div className="app-rule__row">
                    <div className="app-lines">
                        <Checkbox
                            label={rule.name}
                            description={`Made ${madeOn(rule.createdAt)}${done}`}
                            checked={rule.enabled}
                            onChange={toggle}
                        />
                        <p className="meta ng-muted app-rule__explanation">{rule.explanation}</p>
                    </div>
                    <div className="app-rule__actions">
                        <Button size="sm" onClick={() => setRenaming(true)}>
                            Rename
                        </Button>
                        <IconButton
                            icon="trash"
                            label={`Delete the rule ${rule.name}`}
                            variant="outline"
                            onClick={remove}
                        />
                    </div>
                </div>
            )}
        </li>
    );
}
