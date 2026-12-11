import { Button, Card, PageHeader, SegmentedControl } from '@ds';
import { router } from '@inertiajs/react';

import { AdminShell } from '../../../components/AdminShell';
import { CardHeading } from '../../../components/Layout';

interface Report {
    id: number;
    recommendationId: number;
    commentId: number | null;
    kind: string;
    author: string;
    text: string;
    reason: string;
    status: string;
    removed: boolean;
    /** The comment or recommendation is gone; the text is what was reported. */
    deleted: boolean;
    itemTitle: string;
    createdAt: string;
    signedOut: boolean;
}

interface Props {
    status: 'open' | 'hidden' | 'dismissed';
    reports: Report[];
    counts: Record<string, number>;
}

/**
 * Reports of notes and comments, with the text as it was when reported: hide
 * it ("Removed by NewsGeister") or dismiss the report. Who reported is never
 * shown.
 */
export default function Index({ status, reports, counts }: Props) {
    const decide = (id: number, action: 'hide' | 'dismiss') =>
        router.patch(`/admin/reports/${id}`, { action }, { preserveScroll: true });

    return (
        <AdminShell title="Reports">
            <PageHeader title="Reports" subtitle="Notes and comments people reported. Reporters stay anonymous." />
            <SegmentedControl
                label="Status"
                options={[
                    { value: 'open', label: `Open · ${counts.open ?? 0}` },
                    { value: 'hidden', label: `Hidden · ${counts.hidden ?? 0}` },
                    { value: 'dismissed', label: `Dismissed · ${counts.dismissed ?? 0}` },
                ]}
                value={status}
                onChange={(next) => router.get('/admin/reports', next === 'open' ? {} : { status: next })}
            />
            {reports.length === 0 ? (
                <Card>
                    <p className="body ng-muted">No reports here.</p>
                </Card>
            ) : (
                reports.map((r) => (
                    <Card key={r.id}>
                        <div className="app-cardtop">
                            <CardHeading as="h3">
                                {r.kind === 'comment' ? 'Comment' : 'Note'}
                                {r.author ? ` by @${r.author}` : ' by a deleted account'}
                            </CardHeading>
                            <span className="meta ng-muted">
                                {new Date(r.createdAt).toLocaleString('en-GB')}
                                {r.signedOut ? ' · reported signed out' : ''}
                            </span>
                        </div>
                        <div className="app-stack app-stack--tight">
                            <p className="body app-usertext">{r.text}</p>
                            <p className="meta ng-muted">
                                {r.itemTitle ? `On “${r.itemTitle}” · ` : ''}reason: {r.reason}
                                {r.removed ? ' · removed' : ''}
                                {r.deleted ? ` · the ${r.kind} was deleted since` : ''}
                            </p>
                            {r.status === 'open' && (
                                <div className="app-buttons">
                                    {!r.deleted && (
                                        <Button size="sm" variant="danger" onClick={() => decide(r.id, 'hide')}>
                                            Hide
                                        </Button>
                                    )}
                                    <Button size="sm" onClick={() => decide(r.id, 'dismiss')}>
                                        Dismiss
                                    </Button>
                                </div>
                            )}
                        </div>
                    </Card>
                ))
            )}
        </AdminShell>
    );
}
