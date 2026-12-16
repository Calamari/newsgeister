import { useEffect, useState } from 'react';

import { useTexts } from '../lib/i18n';
import { TextInput } from './TextInput';

const texts = {
    en: { hint: '3 to 30 letters, digits or _. This is how others see you.' },
    de: { hint: '3 bis 30 Buchstaben, Ziffern oder _. So sehen dich andere.' },
};

interface Props {
    /** The handle the field starts with, e.g. the current one in Settings. */
    initial?: string;
    /** A server error for the field, shown instead of the live check. A handle the live check refuses shows as an error too. */
    error?: string;
    /** Extra words under the field, before the live check. */
    hint?: string;
    /** The field's label: "Handle" unless a guest page passes its own language's. */
    label?: string;
    /** Called with every change, for forms that keep their data in state. */
    onValueChange?: (value: string) => void;
}

interface Availability {
    handle: string;
    available: boolean;
    message: string;
}

/**
 * The handle field: a TextField named `handle` that asks the server, while
 * someone types, whether the handle is free, and says so in its hint.
 */
export function HandleField({ initial = '', error, hint, label = 'Handle', onValueChange }: Props) {
    const t = useTexts(texts);
    const [value, setValue] = useState(initial);
    const [check, setCheck] = useState<Availability | null>(null);
    const handle = value.trim().replace(/^@/, '').toLowerCase();

    useEffect(() => {
        if (handle === '' || handle === initial) {
            setCheck(null);
            return;
        }
        const controller = new AbortController();
        const timer = window.setTimeout(() => {
            fetch(`/handles/${encodeURIComponent(handle)}`, {
                headers: { Accept: 'application/json' },
                signal: controller.signal,
            })
                .then((response) => (response.ok ? (response.json() as Promise<Availability>) : null))
                .then((result) => setCheck(result))
                .catch(() => undefined);
        }, 300);

        return () => {
            window.clearTimeout(timer);
            controller.abort();
        };
    }, [handle, initial]);

    const current = check && check.handle === handle ? check : null;
    const message = current?.message || hint || t.hint;
    const unavailable = current && !current.available ? current.message : undefined;

    return (
        <TextInput
            label={label}
            name="handle"
            value={value}
            onChange={(event) => {
                setValue(event.target.value);
                onValueChange?.(event.target.value);
            }}
            autoComplete="username"
            autoCapitalize="none"
            spellCheck={false}
            required
            error={error ?? unavailable}
            hint={message}
        />
    );
}
