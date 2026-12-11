import { Button, Card, PageHeader, SegmentedControl, SelectField, StatusBadge } from '@ds';
import { router } from '@inertiajs/react';
import { useState } from 'react';

import { AdminShell } from '../../../components/AdminShell';
import { CardHeading } from '../../../components/Layout';
import { TextArea } from '../../../components/TextArea';

interface ReportEvent {
    kind: string;
    admin: string;
    note: string;
    at: string;
}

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
    location: string;
    explanation: string;
    goodFaith: boolean;
    /** The reporter gave a name or an address; never shown, only that they did. */
    named: boolean;
    basis: string;
    ground: string;
    statement: string;
    handledAt: string | null;
    /** 1 for the first decision, one more for each reversal; 0 while open. */
    decision: number;
    /** Other reports of the same note or comment: a decision applies to them too. */
    others: number;
    objections: Objection[];
    events: ReportEvent[];
}

interface Objection {
    id: number;
    party: 'reporter' | 'author';
    decision: number;
    text: string;
    at: string;
    outcome: '' | 'upheld' | 'reversed' | 'superseded';
    decidedAt: string | null;
}

interface Props {
    status: 'open' | 'hidden' | 'dismissed' | 'objected';
    reports: Report[];
    counts: Record<string, number>;
    grounds: Record<'law' | 'terms', string[]>;
    decideWithinHours: number;
}

const events: Record<string, string> = {
    received: 'Received, receipt sent if there was an address',
    'decided:hidden': 'Hidden',
    'decided:dismissed': 'Dismissed',
    'reporter-notified': 'Reporter told the decision',
    'author-notified': 'Statement of reasons sent to the author',
    'objected:reporter': 'The reporter objected',
    'objected:author': 'The author objected',
    'objection:upheld': 'Objection decided: decision upheld',
    'objection:reversed': 'Objection decided: decision reversed',
};

const outcomes: Record<Objection['outcome'], string> = {
    '': '',
    upheld: 'upheld',
    reversed: 'reversed',
    superseded: 'superseded by a later decision',
};

/** Hours left until the app's own decision target, negative when past. */
function hoursLeft(from: string, within: number) {
    return Math.round((new Date(from).getTime() + within * 3600_000 - Date.now()) / 3600_000);
}

function Deadline({ from, within }: { from: string; within: number }) {
    const left = hoursLeft(from, within);
    if (left < 0) {
        return <StatusBadge status="warn">{`Overdue by ${-left} h`}</StatusBadge>;
    }
    return <StatusBadge status={left < 24 ? 'warn' : 'ok'}>{`${left} h left`}</StatusBadge>;
}

/** Hiding needs the basis, the ground and the facts: the author gets them as the statement of reasons. */
function HideForm({
    report,
    grounds,
    url,
    payload,
    onCancel,
}: {
    report: Report;
    grounds: Props['grounds'];
    /** Where the decision goes: the report itself, or its objection. */
    url: string;
    payload: Record<string, string>;
    onCancel: () => void;
}) {
    const [basis, setBasis] = useState<'law' | 'terms'>(report.reason === 'illegal' ? 'law' : 'terms');
    const [ground, setGround] = useState(grounds[basis][0]);
    const [statement, setStatement] = useState('');
    const [errors, setErrors] = useState<Record<string, string>>({});

    const submit = () =>
        router.patch(
            url,
            { ...payload, basis, ground, statement },
            { preserveScroll: true, onError: (e) => setErrors(e) },
        );

    return (
        <div className="app-stack app-stack--tight">
            <SelectField
                label="Basis"
                options={[
                    { value: 'law', label: 'Illegal content (the law)' },
                    { value: 'terms', label: 'Breaks the terms (section 4)' },
                ]}
                value={basis}
                onChange={(e) => {
                    const next = e.target.value as 'law' | 'terms';
                    setBasis(next);
                    setGround(grounds[next][0]);
                }}
            />
            <SelectField
                label="Ground"
                options={grounds[basis].map((g) => ({ value: g, label: g }))}
                value={ground}
                onChange={(e) => setGround(e.target.value)}
            />
            <TextArea
                label="The facts (the author reads this)"
                value={statement}
                maxLength={2000}
                rows={4}
                onChange={(e) => setStatement(e.target.value)}
                hint={
                    errors.statement ?? errors.ground ?? 'What in the text breaks the law or the terms, in plain words.'
                }
            />
            <div className="app-buttons">
                <Button size="sm" variant="danger" onClick={submit}>
                    Hide and send the statement
                </Button>
                <Button size="sm" onClick={onCancel}>
                    Cancel
                </Button>
            </div>
        </div>
    );
}

function History({ events: list }: { events: ReportEvent[] }) {
    return (
        <details>
            <summary className="meta">History</summary>
            <ul className="app-stack app-stack--tight meta ng-muted">
                {list.map((e, i) => (
                    <li key={i}>
                        {new Date(e.at).toLocaleString('en-GB')} · {events[e.kind] ?? e.kind}
                        {e.admin ? ` · @${e.admin}` : ''}
                        {e.note && e.kind !== 'received' ? ` · ${e.note}` : ''}
                    </li>
                ))}
            </ul>
        </details>
    );
}

/**
 * Reports of notes, comments and pages, with the text as it was when
 * reported: hide it ("Removed by NewsGeister") with a statement of reasons
 * or dismiss the report; decide objections. Who reported is never shown.
 */
export default function Index({ status, reports, counts, grounds, decideWithinHours }: Props) {
    const [hiding, setHiding] = useState<number | null>(null);
    const [reversing, setReversing] = useState<number | null>(null);
    const dismiss = (id: number) =>
        router.patch(`/admin/reports/${id}`, { action: 'dismiss' }, { preserveScroll: true });
    const decideObjection = (id: number, party: Objection['party'], outcome: 'upheld' | 'reversed') =>
        router.patch(`/admin/reports/${id}/objection`, { party, outcome }, { preserveScroll: true });

    return (
        <AdminShell title="Reports">
            <PageHeader
                title="Reports"
                subtitle={`Notices about notes, comments and pages. Reporters stay anonymous. Decide within ${decideWithinHours / 24} days.`}
            />
            <SegmentedControl
                label="Status"
                options={[
                    { value: 'open', label: `Open · ${counts.open ?? 0}` },
                    { value: 'objected', label: `Objected · ${counts.objected ?? 0}` },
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
                                {r.kind === 'comment' ? 'Comment' : r.kind === 'page' ? 'Page' : 'Note'}
                                {r.kind === 'page' ? '' : r.author ? ` by @${r.author}` : ' by a deleted account'}
                            </CardHeading>
                            <span className="meta ng-muted">
                                {new Date(r.createdAt).toLocaleString('en-GB')}
                                {r.signedOut ? ' · reported signed out' : ''}
                            </span>
                        </div>
                        <div className="app-stack app-stack--tight">
                            {r.text && <p className="body app-usertext">{r.text}</p>}
                            {r.location && <p className="meta app-usertext">Where: {r.location}</p>}
                            {r.explanation && <p className="body app-usertext ng-soft">“{r.explanation}”</p>}
                            <p className="meta ng-muted">
                                {r.itemTitle ? `On “${r.itemTitle}” · ` : ''}reason: {r.reason}
                                {r.goodFaith ? ' · good faith confirmed' : ''}
                                {r.named ? ' · reporter left contact details' : ''}
                                {r.removed ? ' · removed' : ''}
                                {r.deleted ? ` · the ${r.kind} was deleted since` : ''}
                            </p>
                            {r.status !== 'open' && r.basis && (
                                <p className="meta ng-muted">
                                    {r.basis === 'law' ? 'Law' : 'Terms'}: {r.ground}. {r.statement}
                                </p>
                            )}
                            {r.others > 0 && (
                                <p className="meta ng-muted">
                                    {`${r.others} other ${r.others === 1 ? 'report' : 'reports'} of this ${r.kind}: a decision here applies to ${r.others === 1 ? 'it' : 'them'} too.`}
                                </p>
                            )}
                            {r.objections.map((o) => (
                                <div key={o.id} className="app-stack app-stack--tight">
                                    <p className="meta">
                                        {o.party === 'author' ? 'The author objected' : 'The reporter objected'} to
                                        decision {o.decision} · {new Date(o.at).toLocaleString('en-GB')}
                                        {o.outcome ? ` · ${outcomes[o.outcome]}` : ''}{' '}
                                        {!o.outcome && <Deadline from={o.at} within={decideWithinHours} />}
                                    </p>
                                    <p className="body app-usertext ng-soft">“{o.text}”</p>
                                    {!o.outcome &&
                                        (reversing === o.id ? (
                                            <HideForm
                                                report={r}
                                                grounds={grounds}
                                                url={`/admin/reports/${r.id}/objection`}
                                                payload={{ party: o.party, outcome: 'reversed' }}
                                                onCancel={() => setReversing(null)}
                                            />
                                        ) : (
                                            <div className="app-buttons">
                                                <Button
                                                    size="sm"
                                                    onClick={() => decideObjection(r.id, o.party, 'upheld')}
                                                >
                                                    Keep the decision
                                                </Button>
                                                <Button
                                                    size="sm"
                                                    onClick={() =>
                                                        r.status === 'hidden'
                                                            ? decideObjection(r.id, o.party, 'reversed')
                                                            : setReversing(o.id)
                                                    }
                                                >
                                                    {r.status === 'hidden'
                                                        ? 'Reverse: show it again'
                                                        : 'Reverse: hide it…'}
                                                </Button>
                                            </div>
                                        ))}
                                </div>
                            ))}
                            {r.status === 'open' &&
                                (hiding === r.id ? (
                                    <HideForm
                                        report={r}
                                        grounds={grounds}
                                        url={`/admin/reports/${r.id}`}
                                        payload={{ action: 'hide' }}
                                        onCancel={() => setHiding(null)}
                                    />
                                ) : (
                                    <div className="app-buttons">
                                        <Deadline from={r.createdAt} within={decideWithinHours} />
                                        {!r.deleted && (
                                            <Button size="sm" variant="danger" onClick={() => setHiding(r.id)}>
                                                {r.kind === 'page' ? 'Act on it…' : 'Hide…'}
                                            </Button>
                                        )}
                                        <Button size="sm" onClick={() => dismiss(r.id)}>
                                            Dismiss
                                        </Button>
                                    </div>
                                ))}
                            {r.events.length > 0 && <History events={r.events} />}
                        </div>
                    </Card>
                ))
            )}
        </AdminShell>
    );
}
