import type { ButtonHTMLAttributes } from 'react';

/**
 * A ghost icon button with a reload arrow, for "run again" in a table row.
 * The design system's icon set has no reload icon, so it is drawn here on
 * the same 16-unit grid with the same stroke, inside the design system's
 * `IconButton` classes. `label` says what happens.
 */
export function ReloadButton({ label, ...rest }: { label: string } & ButtonHTMLAttributes<HTMLButtonElement>) {
    return (
        <button type="button" className="ng-iconbtn ng-iconbtn--ghost" aria-label={label} title={label} {...rest}>
            <svg
                className="ng-icon"
                aria-hidden="true"
                width={18}
                height={18}
                viewBox="0 0 16 16"
                fill="none"
                stroke="currentColor"
                strokeWidth="1.5"
                strokeLinecap="round"
                strokeLinejoin="round"
            >
                <path d="M13 8a5 5 0 1 1-1.46-3.54" />
                <path d="M12 1.5v3H9" />
            </svg>
        </button>
    );
}
