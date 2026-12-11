import { PageHeader } from '@ds';

import { AdminShell } from '../../components/AdminShell';
import { AdminTile, AdminTiles } from '../../components/AdminTile';
import { Notice } from '../../components/Notice';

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

const number = (n: number) => n.toLocaleString('en');
const dollars = (n: number) => `$${n.toFixed(2)}`;
const plural = (n: number, one: string, many: string) => `${number(n)} ${n === 1 ? one : many}`;

/**
 * The admin's front page: warnings for what needs someone now, then a tile
 * per admin page with its headline number.
 */
export default function Overview({ counts, jobs, costDays, warnings }: Props) {
    return (
        <AdminShell title="Overview">
            <PageHeader title="Overview" subtitle="What needs you, then each admin page at a glance" />
            {warnings.length > 0 ? (
                warnings.map((w) => (
                    <Notice key={w.key} status="warn" link={w.href ? { href: w.href, label: w.label } : undefined}>
                        {w.text}
                    </Notice>
                ))
            ) : (
                <Notice>Nothing needs you right now.</Notice>
            )}
            <AdminTiles>
                <AdminTile
                    href="/admin/sources"
                    label="Sources"
                    value={number(counts.sources)}
                    note={counts.failingSources > 0 ? `${number(counts.failingSources)} failing` : 'none failing'}
                />
                <AdminTile
                    href="/admin/labels"
                    label="Labels"
                    value={number(counts.activeLabels)}
                    note="active labels"
                />
                <AdminTile
                    href="/admin/reports"
                    label="Reports"
                    value={number(counts.openReports)}
                    note="open reports"
                />
                <AdminTile
                    href="/admin/people"
                    label="People"
                    value={number(counts.people)}
                    note={`${number(counts.paid)} on the paid plan`}
                />
                <AdminTile
                    href="/admin/costs"
                    label="Costs"
                    value={dollars(counts.cost)}
                    note={
                        counts.unpriced > 0
                            ? `last ${costDays} days, ${plural(counts.unpriced, 'call', 'calls')} unpriced`
                            : `model calls, last ${costDays} days`
                    }
                />
                <AdminTile
                    href="/admin/eval"
                    label="Eval"
                    value={number(counts.evalEntries)}
                    note="entries in the eval set"
                />
                <AdminTile
                    href="/admin/jobs"
                    label="Jobs"
                    value={number(jobs.failed24h)}
                    note={`failed in 24 h · ${number(jobs.waiting)} waiting, ${number(jobs.running)} running`}
                />
            </AdminTiles>
        </AdminShell>
    );
}
