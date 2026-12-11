import { useId } from 'react';
import type { TextareaHTMLAttributes } from 'react';

interface Props extends TextareaHTMLAttributes<HTMLTextAreaElement> {
    label: string;
    hideLabel?: boolean;
    hint?: string;
}

/** The design system's TextField as a text area, for notes and comments. */
export function TextArea({ label, hideLabel, hint, id, ...rest }: Props) {
    const generated = useId();
    const fid = id ?? generated;

    return (
        <div className="ng-field">
            <label htmlFor={fid} className={hideLabel ? 'ng-field__label label ng-sr' : 'ng-field__label label'}>
                {label}
            </label>
            <textarea id={fid} className="ng-input body app-textarea" {...rest} />
            {hint && <div className="ng-field__hint meta">{hint}</div>}
        </div>
    );
}
