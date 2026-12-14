import type { ButtonHTMLAttributes } from 'react';

/**
 * A ghost icon button with an X, for closing a dialog. The design system's
 * icon set has no close icon, so it is drawn here on the same 16-unit grid
 * with the same stroke, inside the design system's `IconButton` classes.
 * `label` is the button's accessible name, "Close" by default.
 */
export function CloseButton({
    label = 'Close',
    className,
    ...rest
}: { label?: string } & ButtonHTMLAttributes<HTMLButtonElement>) {
    return (
        <button
            type="button"
            className={['ng-iconbtn', 'ng-iconbtn--ghost', className].filter(Boolean).join(' ')}
            aria-label={label}
            title={label}
            {...rest}
        >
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
                <path d="M4 4l8 8M12 4l-8 8" />
            </svg>
        </button>
    );
}
