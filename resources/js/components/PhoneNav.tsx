import { Button } from '@ds';
import { router } from '@inertiajs/react';
import { useEffect, useId, useRef, useState } from 'react';
import type { KeyboardEvent, MouseEvent, ReactNode } from 'react';

interface PanelProps {
    /** The navigation: shown as it is on wide screens, folded behind the Menu button below 720px. */
    children?: ReactNode;
    /** Links that sit in the header on wide screens and move into the folded menu on phones. */
    extra?: ReactNode;
    /** `row` for a navigation laid out as a row of links (the admin's). */
    layout?: 'column' | 'row';
}

/** Plain left clicks on same-origin links become Inertia visits, so the page doesn't reload. */
function visitInApp(event: MouseEvent<HTMLDivElement>) {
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
 * returns the Menu `Button`, for the shell's header, and the panel that
 * holds the navigation. Below 720px the panel folds behind the button
 * (`aria-expanded`, `aria-controls`); opening it moves focus to the first
 * link, Escape closes it and gives focus back to the button, and a visit
 * closes it. On wide screens the button is hidden and the panel shows its
 * navigation as it is.
 */
export function usePhoneNav(label = 'Menu') {
    const [open, setOpen] = useState(false);
    const panelRef = useRef<HTMLDivElement>(null);
    const panelId = useId();
    const buttonId = useId();

    useEffect(() => {
        if (open) {
            panelRef.current?.querySelector<HTMLElement>('a, button')?.focus();
        }
    }, [open]);

    function onKeyDown(event: KeyboardEvent<HTMLDivElement>) {
        if (event.key === 'Escape' && open) {
            setOpen(false);
            document.getElementById(buttonId)?.focus();
        }
    }

    function onClick(event: MouseEvent<HTMLDivElement>) {
        visitInApp(event);
        if (event.defaultPrevented || (event.target as HTMLElement).closest('button')) {
            setOpen(false);
        }
    }

    const button = (
        <span className="app-menu">
            <Button
                size="sm"
                id={buttonId}
                aria-expanded={open}
                aria-controls={panelId}
                onClick={() => setOpen((value) => !value)}
            >
                {label}
            </Button>
        </span>
    );

    function panel({ children, extra, layout = 'column' }: PanelProps) {
        const classes = ['app-phonenav', layout === 'row' && 'app-phonenav--row', open && 'app-phonenav--open'];

        return (
            <div
                ref={panelRef}
                id={panelId}
                className={classes.filter(Boolean).join(' ')}
                onClick={onClick}
                onKeyDown={onKeyDown}
            >
                {children}
                {extra && <div className="app-phonenav__extra">{extra}</div>}
            </div>
        );
    }

    return { button, panel, open };
}
