import { Button, Logo, SideNav } from '@ds';
import type { NavItem } from '@ds';
import { Head, Link, router, usePage } from '@inertiajs/react';
import type { ReactNode } from 'react';

import { useLocale } from '../lib/i18n';
import type { TermsUpdate } from '../types/app';
import { Footer } from './Footer';
import { Notice, NoticeBox, toastLink } from './Notice';
import { usePhoneNav } from './PhoneNav';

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

/**
 * The banner about new terms: non-blocking, with what changed and an Accept
 * button. It shows the page's `termsUpdate` unless given an `update`.
 */
export function TermsBanner({ update }: { update?: TermsUpdate }) {
    const page = usePage().props.termsUpdate;
    const locale = useLocale();
    const termsUpdate = update ?? page;
    if (!termsUpdate) {
        return null;
    }

    return (
        <NoticeBox
            status="warn"
            title="New terms"
            actions={
                <>
                    <Button size="sm" onClick={() => router.post('/terms/acceptance')}>
                        Accept
                    </Button>
                    <Link className="app-link app-underline meta" href="/terms">
                        Read the terms
                    </Link>
                </>
            }
        >
            <span lang={locale}>{termsUpdate.changes}</span> Version {termsUpdate.version}.
        </NoticeBox>
    );
}

/**
 * The frame of every signed-in screen: the design system's AppShell layout
 * with the SideNav, and the person's handle on the right. Where AppShell has
 * the "Public feed" chip it links to the person's public page of
 * recommendations, the only public thing about them; it adds Sign out.
 * On phones the SideNav and the header's links fold behind a Menu button
 * (PhoneNav). Every screen ends with the Footer.
 */
export function UserShell({ title, area, children }: Props) {
    const { props, flash } = usePage();
    const handle = props.auth.user?.handle ?? '';
    const canUpgrade = props.auth.user?.canUpgrade ?? false;
    const unread = typeof props.friendsUnread === 'number' ? props.friendsUnread : 0;
    // The Friends entry carries the count of recommendations sent to you
    // that you haven't seen yet; the server stops counting at 100.
    const count = unread > 99 ? '99+' : String(unread);
    const nav = items.map((item) =>
        item.key === 'friends' && unread > 0 ? { ...item, label: `${item.label} · ${count}` } : item,
    );
    const userLinks = (
        <>
            <Link className="app-link app-underline" href={`/@${handle}/recommends`}>
                My recommendations
            </Link>
            <Link className="app-link app-signout" href="/logout" method="post" as="button">
                Sign out
            </Link>
        </>
    );
    const phone = usePhoneNav();
    return (
        <div className="ng-shell">
            <Head title={title} />
            <div className="ng-shell__inner">
                <header className="ng-shell__header">
                    <Link className="ng-shell__home" href="/stream">
                        <Logo />
                    </Link>
                    <div className="ng-shell__user table">
                        {phone.button}
                        <span className="app-desktop-only">
                            <Link className="app-link app-underline" href={`/@${handle}/recommends`}>
                                My recommendations
                            </Link>
                        </span>
                        <span>@{handle}</span>
                        <span className="app-desktop-only">
                            <Link className="app-link app-signout" href="/logout" method="post" as="button">
                                Sign out
                            </Link>
                        </span>
                    </div>
                </header>
                <div className="ng-shell__body">
                    {phone.panel({
                        extra: userLinks,
                        children: (
                            <SideNav
                                items={nav}
                                active={area}
                                footer={
                                    !canUpgrade ? undefined : (
                                        <Link className="app-link app-underline" href="/settings#plan">
                                            Upgrade
                                        </Link>
                                    )
                                }
                            />
                        ),
                    })}
                    <main className="ng-shell__main app-stack">
                        <TermsBanner />
                        {typeof flash.toast === 'string' && (
                            <Notice link={toastLink(flash.toastLink)}>{flash.toast}</Notice>
                        )}
                        {children}
                    </main>
                </div>
                <Footer />
            </div>
        </div>
    );
}
