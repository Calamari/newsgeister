import { useEffect, useId, useRef } from 'react';
import type { ReactNode } from 'react';
import { CloseButton } from './CloseButton';

interface Props {
    open: boolean;
    title: string;
    onClose: () => void;
    /** The close button's accessible name, for dialogs in another language. */
    closeLabel?: string;
    children?: ReactNode;
}

/**
 * A modal dialog on the browser's own dialog element: it keeps focus inside,
 * closes with Escape, and gives focus back to what opened it. Drawn as a
 * design-system card over a dimmed page.
 */
export function Dialog({ open, title, onClose, closeLabel = 'Close', children }: Props) {
    const ref = useRef<HTMLDialogElement>(null);
    const titleId = useId();

    useEffect(() => {
        const dialog = ref.current;
        if (!dialog) {
            return;
        }
        if (open && !dialog.open) {
            dialog.showModal();
        } else if (!open && dialog.open) {
            dialog.close();
        }
    }, [open]);

    return (
        <dialog ref={ref} className="app-dialog" aria-labelledby={titleId} onClose={onClose}>
            {open && (
                <div className="app-stack">
                    <div className="app-cardtop">
                        <h2 id={titleId} className="title-section app-cardhead">
                            {title}
                        </h2>
                        <CloseButton label={closeLabel} className="app-dialog__close" onClick={onClose} />
                    </div>
                    {children}
                </div>
            )}
        </dialog>
    );
}
