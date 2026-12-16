import { Card, Icon } from '@ds';
import { Link, router } from '@inertiajs/react';
import { useEffect, useId, useRef, useState } from 'react';
import type { FocusEvent, KeyboardEvent } from 'react';

import { useTexts } from '../lib/i18n';
import { HandleAvatar } from './HandleAvatar';

const texts = {
    en: {
        label: 'Your account',
        myRecommendations: 'My recommendations',
        logOut: 'Log out',
    },
    de: {
        label: 'Dein Konto',
        myRecommendations: 'Meine Empfehlungen',
        logOut: 'Abmelden',
    },
};

/**
 * The person's handle in the top right corner of the shell, as a button
 * that folds out their own links: My recommendations and Log out. It is a
 * disclosure (`aria-expanded`, `aria-controls`): opening it moves focus to
 * the first link, Escape closes it and gives focus back to the button, and
 * a click outside, focus leaving it or a visit closes it.
 */
export function UserMenu({ handle }: { handle: string }) {
    const t = useTexts(texts);
    const [open, setOpen] = useState(false);
    const rootRef = useRef<HTMLDivElement>(null);
    const buttonRef = useRef<HTMLButtonElement>(null);
    const panelId = useId();

    useEffect(() => {
        if (!open) {
            return;
        }
        rootRef.current?.querySelector<HTMLElement>('.app-usermenu__panel a')?.focus();

        function onPointerDown(event: PointerEvent) {
            if (!rootRef.current?.contains(event.target as Node)) {
                setOpen(false);
            }
        }
        document.addEventListener('pointerdown', onPointerDown);
        const stopListening = router.on('start', () => setOpen(false));

        return () => {
            document.removeEventListener('pointerdown', onPointerDown);
            stopListening();
        };
    }, [open]);

    function onKeyDown(event: KeyboardEvent<HTMLDivElement>) {
        if (event.key === 'Escape' && open) {
            setOpen(false);
            buttonRef.current?.focus();
        }
    }

    function onBlur(event: FocusEvent<HTMLDivElement>) {
        if (open && !rootRef.current?.contains(event.relatedTarget as Node | null)) {
            setOpen(false);
        }
    }

    return (
        <div ref={rootRef} className="app-usermenu" onKeyDown={onKeyDown} onBlur={onBlur}>
            <button
                ref={buttonRef}
                type="button"
                className="app-usermenu__button"
                aria-label={`${t.label}: @${handle}`}
                aria-expanded={open}
                aria-controls={panelId}
                onClick={() => setOpen((value) => !value)}
            >
                <HandleAvatar handle={handle} size="sm" />
                <span className="app-usermenu__handle">@{handle}</span>
                <Icon name="down" size={16} />
            </button>
            <Card as="div" padding="sm" id={panelId} className="app-usermenu__panel" hidden={!open}>
                <Link className="app-link" href={`/@${handle}/recommends`}>
                    {t.myRecommendations}
                </Link>
                <Link className="app-link app-signout" href="/logout" method="post" as="button">
                    {t.logOut}
                </Link>
            </Card>
        </div>
    );
}
