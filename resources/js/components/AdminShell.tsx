import { Logo } from '@ds';
import { Head, Link, usePage } from '@inertiajs/react';
import type { ReactNode } from 'react';

import { useTexts } from '../lib/i18n';
import { Footer } from './Footer';
import { ConnectionNotice } from './ConnectionNotice';
import { Notice } from './Notice';
import { usePhoneNav } from './PhoneNav';

interface Props {
    /** The browser title; " · Admin" is added. */
    title: string;
    children?: ReactNode;
}

const texts = {
    en: {
        areas: {
            '/admin': 'Overview',
            '/admin/sources': 'Sources',
            '/admin/expanders': 'Expanders',
            '/admin/eval': 'Eval',
            '/admin/eval/runs': 'Runs',
            '/admin/labels': 'Labels',
            '/admin/costs': 'Costs',
            '/admin/reports': 'Reports',
            '/admin/people': 'People',
            '/admin/jobs': 'Jobs',
        } as Record<string, string>,
        nav: 'Admin areas',
        admin: 'Admin',
        menu: 'Menu',
    },
    de: {
        areas: {
            '/admin': 'Übersicht',
            '/admin/sources': 'Quellen',
            '/admin/expanders': 'Expander',
            '/admin/eval': 'Eval',
            '/admin/eval/runs': 'Läufe',
            '/admin/labels': 'Labels',
            '/admin/costs': 'Kosten',
            '/admin/reports': 'Meldungen',
            '/admin/people': 'Personen',
            '/admin/jobs': 'Jobs',
        } as Record<string, string>,
        nav: 'Admin-Bereiche',
        admin: 'Admin',
        menu: 'Menü',
    },
};

const areas = [
    '/admin',
    '/admin/sources',
    '/admin/expanders',
    '/admin/eval',
    '/admin/eval/runs',
    '/admin/labels',
    '/admin/costs',
    '/admin/reports',
    '/admin/people',
    '/admin/jobs',
].map((href) => ({ href }));

/** The area of the admin a URL belongs to: the longest matching prefix (Overview only for /admin itself). */
function activeArea(url: string): string {
    const path = url.split('?')[0];
    const matches = areas.filter(
        (area) => path === area.href || (area.href !== '/admin' && path.startsWith(`${area.href}/`)),
    );

    return matches.sort((a, b) => b.href.length - a.href.length)[0]?.href ?? '';
}

/**
 * The frame of the operator screens under /admin. It looks like the design
 * system's AppShell but carries no person, feed visibility or SideNav: the
 * admin areas are a row of links in the header, used by whoever runs the instance.
 */
export function AdminShell({ title, children }: Props) {
    const { url, flash } = usePage();
    const t = useTexts(texts);
    const active = activeArea(url);
    const phone = usePhoneNav(t.menu);

    return (
        <div className="ng-shell">
            <Head title={`${title} · ${t.admin}`} />
            <div className="ng-shell__inner">
                <header className="ng-shell__header">
                    <div className="app-shellstart">
                        {phone.button}
                        <Link className="ng-shell__home" href="/admin">
                            <Logo />
                        </Link>
                    </div>
                    {phone.panel({
                        layout: 'row',
                        children: (
                            <nav className="app-adminnav nav" aria-label={t.nav}>
                                {areas.map((area) => (
                                    <Link
                                        key={area.href}
                                        className="app-link"
                                        href={area.href}
                                        aria-current={area.href === active ? 'page' : undefined}
                                    >
                                        {t.areas[area.href]}
                                    </Link>
                                ))}
                            </nav>
                        ),
                    })}
                    <div className="ng-shell__user table">
                        <span className="ng-shell__vis">{t.admin}</span>
                    </div>
                </header>
                <div className="ng-shell__body">
                    <main className="ng-shell__main app-stack">
                        <ConnectionNotice />
                        {typeof flash.toast === 'string' && <Notice>{flash.toast}</Notice>}
                        {children}
                    </main>
                </div>
                <Footer />
            </div>
        </div>
    );
}
