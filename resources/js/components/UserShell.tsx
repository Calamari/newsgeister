import { Button, Logo, SideNav } from '@ds';
import type { NavItem } from '@ds';
import { Head, Link, router, usePage } from '@inertiajs/react';
import type { ReactNode } from 'react';

import { useLocale, useTexts } from '../lib/i18n';
import type { TermsUpdate } from '../types/app';
import { Footer } from './Footer';
import { ConnectionNotice } from './ConnectionNotice';
import { Notice, NoticeBox, toastLink } from './Notice';
import { usePhoneNav } from './PhoneNav';

export type Area = 'stream' | 'sources' | 'friends' | 'stats' | 'agent' | 'settings';

const texts = {
    en: {
        nav: {
            stream: 'Stream',
            sources: 'Sources',
            friends: 'Friends',
            stats: 'Stats',
            agent: 'Agent',
            settings: 'Settings',
        },
        newTerms: 'New terms',
        accept: 'Accept',
        readTerms: 'Read the terms',
        version: (version: string) => `Version ${version}.`,
        myRecommendations: 'My recommendations',
        signOut: 'Sign out',
        upgrade: 'Upgrade',
        menu: 'Menu',
    },
    de: {
        nav: {
            stream: 'Stream',
            sources: 'Quellen',
            friends: 'Freunde',
            stats: 'Statistik',
            agent: 'Agent',
            settings: 'Einstellungen',
        },
        newTerms: 'Neue Nutzungsbedingungen',
        accept: 'Akzeptieren',
        readTerms: 'Nutzungsbedingungen lesen',
        version: (version: string) => `Version ${version}.`,
        myRecommendations: 'Meine Empfehlungen',
        signOut: 'Abmelden',
        upgrade: 'Upgrade',
        menu: 'Menü',
    },
};

const items: Omit<NavItem, 'label'>[] = [
    { key: 'stream', icon: 'stream', href: '/stream' },
    { key: 'sources', icon: 'sources', href: '/sources' },
    { key: 'friends', icon: 'friends', href: '/friends' },
    { key: 'stats', icon: 'stats', href: '/stats' },
    { key: 'agent', icon: 'agent', href: '/agent' },
    { key: 'settings', icon: 'settings', href: '/settings' },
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
    const t = useTexts(texts);
    const termsUpdate = update ?? page;
    if (!termsUpdate) {
        return null;
    }

    return (
        <NoticeBox
            status="warn"
            title={t.newTerms}
            actions={
                <>
                    <Button size="sm" onClick={() => router.post('/terms/acceptance')}>
                        {t.accept}
                    </Button>
                    <Link className="app-link app-underline meta" href="/terms">
                        {t.readTerms}
                    </Link>
                </>
            }
        >
            <span lang={locale}>{termsUpdate.changes}</span> {t.version(termsUpdate.version)}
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
    const t = useTexts(texts);
    const handle = props.auth.user?.handle ?? '';
    const canUpgrade = props.auth.user?.canUpgrade ?? false;
    const unread = typeof props.friendsUnread === 'number' ? props.friendsUnread : 0;
    // The Friends entry carries the count of recommendations sent to you
    // that you haven't seen yet; the server stops counting at 100.
    const count = unread > 99 ? '99+' : String(unread);
    const nav: NavItem[] = items.map((item) => {
        const label = t.nav[item.key as Area];

        return { ...item, label: item.key === 'friends' && unread > 0 ? `${label} · ${count}` : label };
    });
    const userLinks = (
        <>
            <Link className="app-link app-underline" href={`/@${handle}/recommends`}>
                {t.myRecommendations}
            </Link>
            <Link className="app-link app-signout" href="/logout" method="post" as="button">
                {t.signOut}
            </Link>
        </>
    );
    const phone = usePhoneNav(t.menu);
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
                                {t.myRecommendations}
                            </Link>
                        </span>
                        <span>@{handle}</span>
                        <span className="app-desktop-only">
                            <Link className="app-link app-signout" href="/logout" method="post" as="button">
                                {t.signOut}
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
                                            {t.upgrade}
                                        </Link>
                                    )
                                }
                            />
                        ),
                    })}
                    <main className="ng-shell__main app-stack">
                        <TermsBanner />
                        <ConnectionNotice />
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
