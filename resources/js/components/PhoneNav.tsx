import { router } from '@inertiajs/react';
import { useEffect, useId, useRef, useState } from 'react';
import type { MouseEvent, ReactNode } from 'react';

import { CloseButton } from './CloseButton';

interface PanelProps {
    /** The navigation: shown as it is on wide screens, and in the drawer below 720px. */
    children?: ReactNode;
    /** `row` for a navigation laid out as a row of links (the admin's); the drawer stacks it. */
    layout?: 'column' | 'row';
}

/** Below this width the navigation moves into the drawer: the design system's 720px breakpoint. */
const phone = '(max-width: 720px)';

/** Plain left clicks on same-origin links become Inertia visits, so the page doesn't reload. */
function visitInApp(event: MouseEvent<HTMLElement>) {
    const link = (event.target as HTMLElement).closest('a');
    if (!link || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) {
        return;
    }
    if (link.origin !== window.location.origin || link.target) {
        return;
    }
    event.preventDefault();
    router.visit(link.pathname + link.search + link.hash);
}

/**
 * The collapsed phone navigation the design system's AppShell lacks. It
 * returns a burger `button`, for the shell's header, and a `panel` that
 * holds the navigation. On wide screens the button is hidden and the panel
 * shows the navigation as it is. Below 720px the panel is hidden and the
 * burger opens a drawer from the left with the same navigation: a modal
 * dialog element, so focus stays inside, Escape closes it and focus goes
 * back to the burger. A visit, a click on the dimmed page and widening the
 * window close it too. The design system's icon set has no burger, so it
 * is drawn like CloseButton's X, inside the IconButton classes.
 */
export function usePhoneNav(label = 'Menu') {
    const [open, setOpen] = useState(false);
    const drawerRef = useRef<HTMLDialogElement>(null);
    const drawerId = useId();

    useEffect(() => {
        const drawer = drawerRef.current;
        if (!drawer) {
            return;
        }
        if (open && !drawer.open) {
            drawer.showModal();
            drawer.querySelector<HTMLElement>('nav a, nav button, a')?.focus();
        } else if (!open && drawer.open) {
            drawer.close();
        }
        if (!open) {
            return;
        }
        const stopListening = router.on('start', () => setOpen(false));
        const media = window.matchMedia(phone);
        const onWiden = () => !media.matches && setOpen(false);
        media.addEventListener('change', onWiden);

        return () => {
            stopListening();
            media.removeEventListener('change', onWiden);
        };
    }, [open]);

    function onClick(event: MouseEvent<HTMLDialogElement>) {
        // A click on the dialog element itself, not its content, is a click on the backdrop.
        if (event.target === event.currentTarget) {
            setOpen(false);

            return;
        }
        visitInApp(event);
        if (event.defaultPrevented) {
            setOpen(false);
        }
    }

    const button = (
        <button
            type="button"
            className="ng-iconbtn ng-iconbtn--ghost app-burger"
            aria-label={label}
            title={label}
            aria-expanded={open}
            aria-controls={drawerId}
            onClick={() => setOpen(true)}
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
                <path d="M2 4h12M2 8h12M2 12h12" />
            </svg>
        </button>
    );

    function panel({ children, layout = 'column' }: PanelProps) {
        return (
            <>
                <div className={['app-phonenav', layout === 'row' && 'app-phonenav--row'].filter(Boolean).join(' ')}>
                    {children}
                </div>
                <dialog
                    ref={drawerRef}
                    id={drawerId}
                    className="app-drawer"
                    aria-label={label}
                    onClose={() => setOpen(false)}
                    onClick={onClick}
                >
                    {open && (
                        <div className="app-drawer__body">
                            <CloseButton className="app-drawer__close" onClick={() => setOpen(false)} />
                            {children}
                        </div>
                    )}
                </dialog>
            </>
        );
    }

    return { button, panel, open };
}
