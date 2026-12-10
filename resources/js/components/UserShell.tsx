import { Button, Logo, SideNav } from '@ds';
import type { NavItem } from '@ds';
import { Head, Link, router, usePage } from '@inertiajs/react';
import { useEffect, useId, useRef, useState } from 'react';
import type { KeyboardEvent, MouseEvent, ReactNode } from 'react';

import { Notice } from './Notice';

export type Area = 'stream' | 'sources' | 'friends' | 'stats' | 'agent' | 'settings';

const items: NavItem[] = [
    { key: 'stream', label: 'Stream', icon: 'stream', href: '/stream' },
    { key: 'sources', label: 'Sources', icon: 'sources', href: '/sources' },
    { key: 'friends', label: 'Friends', icon: 'friends', href: '/friends' },
    { key: 'stats', label: 'Stats', icon: 'stats', href: '/stats' },
    { key: 'agent', label: 'Agent', icon: 'agent', href: '/agent' },
    { key: 'settings', label: 'Settings', icon: 'settings', href: '/settings' },
];

interface Props {
    /** The browser title. */
    title: string;
    /** The SideNav entry this screen belongs to. */
    area: Area;
    children?: ReactNode;
}

/** SideNav draws plain links; plain left clicks become Inertia visits so the page doesn't reload. */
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
 * The frame of every signed-in screen: the design system's AppShell layout
 * with the SideNav, and the person's handle on the right. Unlike AppShell it
 * shows no "Public feed" chip (feeds are not public yet) and adds Sign out.
 * On narrow screens the SideNav folds away behind a Menu button.
 */
export function UserShell({ title, area, children }: Props) {
    const { props, flash } = usePage();
    const handle = props.auth.user?.handle ?? '';
    const [menuOpen, setMenuOpen] = useState(false);
    const nav = useRef<HTMLDivElement>(null);
    const navId = useId();
    const menuId = useId();

    useEffect(() => {
        if (menuOpen) {
            nav.current?.querySelector('a')?.focus();
        }
    }, [menuOpen]);

    function closeMenu(event: KeyboardEvent<HTMLDivElement>) {
        if (event.key === 'Escape' && menuOpen) {
            setMenuOpen(false);
            document.getElementById(menuId)?.focus();
        }
    }

    function visit(event: MouseEvent<HTMLDivElement>) {
        visitInApp(event);
        if (event.defaultPrevented) {
            setMenuOpen(false);
        }
    }

    return (
        <div className="ng-shell">
            <Head title={title} />
            <div className="ng-shell__inner">
                <header className="ng-shell__header">
                    <Link className="ng-shell__home" href="/stream">
                        <Logo />
                    </Link>
                    <div className="ng-shell__user table">
                        <span className="app-menu">
                            <Button
                                size="sm"
                                id={menuId}
                                aria-expanded={menuOpen}
                                aria-controls={navId}
                                onClick={() => setMenuOpen((open) => !open)}
                            >
                                Menu
                            </Button>
                        </span>
                        <span>@{handle}</span>
                        <Link className="app-link app-signout" href="/logout" method="post" as="button">
                            Sign out
                        </Link>
                    </div>
                </header>
                <div className="ng-shell__body">
                    <div
                        ref={nav}
                        id={navId}
                        className={menuOpen ? 'app-sidenav app-sidenav--open' : 'app-sidenav'}
                        onClick={visit}
                        onKeyDown={closeMenu}
                    >
                        <SideNav
                            items={items}
                            active={area}
                            footer={
                                <Link className="app-link app-underline" href="/settings#plan">
                                    Go ad-free
                                </Link>
                            }
                        />
                    </div>
                    <main className="ng-shell__main app-stack">
                        {typeof flash.toast === 'string' && <Notice>{flash.toast}</Notice>}
                        {children}
                    </main>
                </div>
            </div>
        </div>
    );
}
