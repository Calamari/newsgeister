import { useId } from 'react';
import type { TextareaHTMLAttributes } from 'react';

interface Props extends TextareaHTMLAttributes<HTMLTextAreaElement> {
    label: string;
    hideLabel?: boolean;
    hint?: string;
    /** The server's message about the text; shown instead of the hint, and announced. */
    error?: string;
}

/** The design system's TextField as a text area, for notes and comments; an error works as in TextInput. */
export function TextArea({ label, hideLabel, hint, error, id, ...rest }: Props) {
    const generated = useId();
    const fid = id ?? generated;
    const note = error ?? hint;

    return (
        <div className="ng-field">
            <label htmlFor={fid} className={hideLabel ? 'ng-field__label label ng-sr' : 'ng-field__label label'}>
                {label}
            </label>
            <textarea
                id={fid}
                className="ng-input body app-textarea"
                aria-invalid={error ? true : undefined}
                aria-describedby={note ? `${fid}-note` : undefined}
                {...rest}
            />
            {note && (
                <div
                    id={`${fid}-note`}
                    className={error ? 'ng-field__hint meta app-error' : 'ng-field__hint meta'}
                    role={error ? 'alert' : undefined}
                >
                    {note}
                </div>
            )}
        </div>
    );
}
