import { PageHeader } from '@ds';

import { AdminShell } from '../../components/AdminShell';
import { AdminTile, AdminTiles } from '../../components/AdminTile';
import { Notice } from '../../components/Notice';
import { useFormat } from '../../lib/format';
import { useTexts } from '../../lib/i18n';

const texts = {
    en: {
        title: 'Overview',
        subtitle: 'What needs you, then each admin page at a glance',
        nothing: 'Nothing needs you right now.',
        sources: 'Sources',
        failing: (n: string) => `${n} failing`,
        noneFailing: 'none failing',
        labels: 'Labels',
        activeLabels: 'active labels',
        reports: 'Reports',
        openReports: 'open reports',
        people: 'People',
        onPaid: (n: string) => `${n} on the paid plan`,
        costs: 'Costs',
        unpriced: (days: number, n: number, formatted: string) =>
            `last ${days} days, ${formatted} ${n === 1 ? 'call' : 'calls'} unpriced`,
        modelCalls: (days: number) => `model calls, last ${days} days`,
        eval: 'Eval',
        evalEntries: 'entries in the eval set',
        jobs: 'Jobs',
        jobsNote: (waiting: string, running: string) => `failed in 24 h · ${waiting} waiting, ${running} running`,
    },
    de: {
        title: 'Übersicht',
        subtitle: 'Was dich braucht, dann jede Admin-Seite auf einen Blick',
        nothing: 'Gerade braucht dich nichts.',
        sources: 'Quellen',
        failing: (n: string) => `${n} mit Fehlern`,
        noneFailing: 'keine mit Fehlern',
        labels: 'Labels',
        activeLabels: 'aktive Labels',
        reports: 'Meldungen',
        openReports: 'offene Meldungen',
        people: 'Personen',
        onPaid: (n: string) => `${n} im bezahlten Tarif`,
        costs: 'Kosten',
        unpriced: (days: number, n: number, formatted: string) =>
            `letzte ${days} Tage, ${formatted} ${n === 1 ? 'Aufruf' : 'Aufrufe'} ohne Preis`,
        modelCalls: (days: number) => `Modellaufrufe, letzte ${days} Tage`,
        eval: 'Eval',
        evalEntries: 'Einträge im Eval-Set',
        jobs: 'Jobs',
        jobsNote: (waiting: string, running: string) =>
            `fehlgeschlagen in 24 h · ${waiting} wartend, ${running} laufend`,
    },
};

interface Counts {
    sources: number;
    failingSources: number;
    activeLabels: number;
    openReports: number;
    people: number;
    paid: number;
    evalEntries: number;
    /** What model calls cost in the costs page's window, in dollars. */
    cost: number;
    /** Calls without a known price, not in cost. */
    unpriced: number;
    failedRefunds: number;
    duplicateSubscriptions: number;
    digestsFailed24h: number;
}

/** Something that needs an admin now; it goes away when its condition does. */
interface Warning {
    key: string;
    text: string;
    /** The admin page to see it on; empty when there is none. */
    href: string;
    /** The link's text, which says where it goes. */
    label: string;
}

interface Props {
    counts: Counts;
    jobs: { waiting: number; running: number; failed24h: number };
    costDays: number;
    warnings: Warning[];
}

const dollars = (n: number) => `$${n.toFixed(2)}`;

/**
 * The admin's front page: warnings for what needs someone now, then a tile
 * per admin page with its headline number.
 */
export default function Overview({ counts, jobs, costDays, warnings }: Props) {
    const t = useTexts(texts);
    const number = useFormat().number;

    return (
        <AdminShell title={t.title}>
            <PageHeader title={t.title} subtitle={t.subtitle} />
            {warnings.length > 0 ? (
                warnings.map((w) => (
                    <Notice key={w.key} status="warn" link={w.href ? { href: w.href, label: w.label } : undefined}>
                        {w.text}
                    </Notice>
                ))
            ) : (
                <Notice>{t.nothing}</Notice>
            )}
            <AdminTiles>
                <AdminTile
                    href="/admin/sources"
                    label={t.sources}
                    value={number(counts.sources)}
                    note={counts.failingSources > 0 ? t.failing(number(counts.failingSources)) : t.noneFailing}
                />
                <AdminTile
                    href="/admin/labels"
                    label={t.labels}
                    value={number(counts.activeLabels)}
                    note={t.activeLabels}
                />
                <AdminTile
                    href="/admin/reports"
                    label={t.reports}
                    value={number(counts.openReports)}
                    note={t.openReports}
                />
                <AdminTile
                    href="/admin/people"
                    label={t.people}
                    value={number(counts.people)}
                    note={t.onPaid(number(counts.paid))}
                />
                <AdminTile
                    href="/admin/costs"
                    label={t.costs}
                    value={dollars(counts.cost)}
                    note={
                        counts.unpriced > 0
                            ? t.unpriced(costDays, counts.unpriced, number(counts.unpriced))
                            : t.modelCalls(costDays)
                    }
                />
                <AdminTile href="/admin/eval" label={t.eval} value={number(counts.evalEntries)} note={t.evalEntries} />
                <AdminTile
                    href="/admin/jobs"
                    label={t.jobs}
                    value={number(jobs.failed24h)}
                    note={t.jobsNote(number(jobs.waiting), number(jobs.running))}
                />
            </AdminTiles>
        </AdminShell>
    );
}
