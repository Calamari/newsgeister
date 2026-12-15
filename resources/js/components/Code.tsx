import { diffLines } from 'diff';
import { useId } from 'react';
import type { TextareaHTMLAttributes } from 'react';

interface AreaProps extends TextareaHTMLAttributes<HTMLTextAreaElement> {
    label: string;
    hint?: string;
    /** The server's message about the code; shown instead of the hint, and announced. */
    error?: string;
}

/** A text area for a script: TextArea's field with code lines (no wrapping, spaces kept). Used for expander scripts. */
export function CodeArea({ label, hint, error, id, rows = 18, ...rest }: AreaProps) {
    const generated = useId();
    const fid = id ?? generated;
    const note = error ?? hint;

    return (
        <div className="ng-field">
            <label htmlFor={fid} className="ng-field__label label">
                {label}
            </label>
            <textarea
                id={fid}
                rows={rows}
                spellCheck={false}
                autoCapitalize="off"
                autoCorrect="off"
                className="ng-input body app-textarea app-code"
                aria-invalid={error ? true : undefined}
                aria-describedby={note ? `${fid}-note` : undefined}
                {...rest}
            />
            {note && (
                <div id={`${fid}-note`} className="ng-field__hint meta app-usertext" role={error ? 'alert' : undefined}>
                    {note}
                </div>
            )}
        </div>
    );
}

/** Read-only code or program output on a sunken block, lines kept as they are. */
export function CodeBlock({ children, label }: { children: string; label?: string }) {
    return (
        <pre className="meta app-code app-codeblock" aria-label={label}>
            {children}
        </pre>
    );
}

/** The lines one script changed against another: removed lines marked − in the warning colour, added ones + in the healthy colour, the rest plain. */
export function ScriptDiff({ before, after, label }: { before: string; after: string; label: string }) {
    const parts = diffLines(before, after);

    return (
        <pre className="meta app-code app-codeblock" aria-label={label}>
            {parts.flatMap((part, i) =>
                part.value
                    .replace(/\n$/, '')
                    .split('\n')
                    .map((line, j) => {
                        const kind = part.added ? 'add' : part.removed ? 'del' : 'same';
                        const mark = part.added ? '+ ' : part.removed ? '− ' : '  ';

                        return (
                            <span key={`${i}-${j}`} className={`app-diff__line app-diff__${kind}`}>
                                {mark}
                                {line}
                                {'\n'}
                            </span>
                        );
                    }),
            )}
        </pre>
    );
}
