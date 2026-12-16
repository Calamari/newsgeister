import { router } from '@inertiajs/react';
import { useEffect, useId, useState } from 'react';
import type { InputHTMLAttributes, ReactNode } from 'react';

interface Props extends InputHTMLAttributes<HTMLInputElement> {
    label: string;
    hideLabel?: boolean;
    hint?: string;
    /** A link at the end of the label's line, such as "Forgot your password?". */
    aside?: ReactNode;
    /** The server's message about the value; shown instead of the hint, and announced. */
    error?: string;
    /**
     * A check of the value in the browser: the message to show, or nothing
     * when the value is fine. It runs once the field was left, then on every
     * change, and takes the server's message's place as soon as the value is
     * edited. An empty field is never checked.
     */
    check?: (value: string) => string | undefined;
}

/**
 * The design system's TextField with an error: the error replaces the hint
 * in the danger colour, marks the input invalid with a danger border, is tied to it with aria-describedby and is
 * announced when it appears (role="alert").
 */
export function TextInput({
    label,
    hideLabel,
    hint,
    aside,
    error: serverError,
    check,
    id,
    onChange,
    onBlur,
    ...rest
}: Props) {
    const generated = useId();
    const fid = id ?? generated;
    const [typed, setTyped] = useState<string | null>(null);
    const [left, setLeft] = useState(false);
    const [edited, setEdited] = useState(false);
    // A finished request brings the server's verdict (and may have emptied the
    // field), so what was typed before it no longer counts.
    useEffect(
        () =>
            router.on('finish', () => {
                setEdited(false);
                setTyped(null);
            }),
        [],
    );
    const found = check && left && typed ? check(typed) : undefined;
    const error = serverError && !edited ? serverError : found;
    const note = error ?? hint;
    const labelEl = (
        <label htmlFor={fid} className={hideLabel ? 'ng-field__label label ng-sr' : 'ng-field__label label'}>
            {label}
        </label>
    );

    return (
        <div className="ng-field">
            {aside ? (
                <div className="app-fieldlabel">
                    {labelEl}
                    {aside}
                </div>
            ) : (
                labelEl
            )}
            <input
                id={fid}
                className="ng-input body"
                aria-invalid={error ? true : undefined}
                aria-describedby={note ? `${fid}-note` : undefined}
                {...rest}
                onChange={(event) => {
                    if (check) {
                        setTyped(event.target.value);
                        setEdited(true);
                    }
                    onChange?.(event);
                }}
                onBlur={(event) => {
                    if (check) {
                        setTyped(event.target.value);
                        setLeft(true);
                    }
                    onBlur?.(event);
                }}
            />
            {note && (
                <div id={`${fid}-note`} className="ng-field__hint meta" role={error ? 'alert' : undefined}>
                    {note}
                </div>
            )}
        </div>
    );
}
