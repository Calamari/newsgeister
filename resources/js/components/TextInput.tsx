import { useId } from 'react';
import type { InputHTMLAttributes } from 'react';

interface Props extends InputHTMLAttributes<HTMLInputElement> {
    label: string;
    hideLabel?: boolean;
    hint?: string;
    /** The server's message about the value; shown instead of the hint, and announced. */
    error?: string;
}

/**
 * The design system's TextField with an error: the error replaces the hint,
 * marks the input invalid, is tied to it with aria-describedby and is
 * announced when it appears (role="alert").
 */
export function TextInput({ label, hideLabel, hint, error, id, ...rest }: Props) {
    const generated = useId();
    const fid = id ?? generated;
    const note = error ?? hint;

    return (
        <div className="ng-field">
            <label htmlFor={fid} className={hideLabel ? 'ng-field__label label ng-sr' : 'ng-field__label label'}>
                {label}
            </label>
            <input
                id={fid}
                className="ng-input body"
                aria-invalid={error ? true : undefined}
                aria-describedby={note ? `${fid}-note` : undefined}
                {...rest}
            />
            {note && (
                <div id={`${fid}-note`} className="ng-field__hint meta" role={error ? 'alert' : undefined}>
                    {note}
                </div>
            )}
        </div>
    );
}
