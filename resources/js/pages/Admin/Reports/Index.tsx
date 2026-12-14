import { Button, Card, PageHeader, SegmentedControl, SelectField, StatusBadge } from '@ds';
import { router } from '@inertiajs/react';
import { useState } from 'react';

import { AdminShell } from '../../../components/AdminShell';
import { CardHeading } from '../../../components/Layout';
import { TextArea } from '../../../components/TextArea';
import { useFormat } from '../../../lib/format';
import { useTexts } from '../../../lib/i18n';

const texts = {
    en: {
        events: {
            received: 'Received, receipt sent if there was an address',
            'decided:hidden': 'Hidden',
            'decided:dismissed': 'Dismissed',
            'reporter-notified': 'Reporter told the decision',
            'author-notified': 'Statement of reasons sent to the author',
            'objected:reporter': 'The reporter objected',
            'objected:author': 'The author objected',
            'objection:upheld': 'Objection decided: decision upheld',
            'objection:reversed': 'Objection decided: decision reversed',
        } as Record<string, string>,
        outcomes: { '': '', upheld: 'upheld', reversed: 'reversed', superseded: 'superseded by a later decision' },
        overdue: (h: number) => `Overdue by ${h} h`,
        left: (h: number) => `${h} h left`,
        basis: 'Basis',
        law: 'Illegal content (the law)',
        terms: 'Breaks the terms (section 4)',
        ground: 'Ground',
        facts: 'The facts (the author reads this)',
        factsHint: 'What in the text breaks the law or the terms, in plain words.',
        hide: 'Hide and send the statement',
        cancel: 'Cancel',
        history: 'History',
        title: 'Reports',
        subtitle: (days: number) =>
            `Notices about notes, comments and pages. Reporters stay anonymous. Decide within ${days} days.`,
        status: 'Status',
        open: (n: number) => `Open · ${n}`,
        objected: (n: number) => `Objected · ${n}`,
        hidden: (n: number) => `Hidden · ${n}`,
        dismissed: (n: number) => `Dismissed · ${n}`,
        none: 'No reports here.',
        kinds: { comment: 'Comment', page: 'Page', note: 'Note' } as Record<string, string>,
        by: (author: string) => ` by @${author}`,
        byDeleted: ' by a deleted account',
        signedOut: ' · reported signed out',
        where: (location: string) => `Where: ${location}`,
        on: (title: string) => `On “${title}” · `,
        reason: (reason: string) => `reason: ${reason}`,
        goodFaith: ' · good faith confirmed',
        named: ' · reporter left contact details',
        removed: ' · removed',
        deleted: (kind: string) => ` · the ${kind} was deleted since`,
        lawBasis: 'Law',
        termsBasis: 'Terms',
        others: (n: number, kind: string) =>
            `${n} other ${n === 1 ? 'report' : 'reports'} of this ${kind}: a decision here applies to ${n === 1 ? 'it' : 'them'} too.`,
        objectedBy: (author: boolean, decision: number) =>
            `${author ? 'The author objected' : 'The reporter objected'} to decision ${decision}`,
        keep: 'Keep the decision',
        showAgain: 'Reverse: show it again',
        hideIt: 'Reverse: hide it…',
        actOnIt: 'Act on it…',
        hideReport: 'Hide…',
        dismiss: 'Dismiss',
    },
    de: {
        events: {
            received: 'Eingegangen, Eingangsbestätigung verschickt, falls es eine Adresse gab',
            'decided:hidden': 'Ausgeblendet',
            'decided:dismissed': 'Abgelehnt',
            'reporter-notified': 'Meldender über die Entscheidung informiert',
            'author-notified': 'Begründung an den Autor geschickt',
            'objected:reporter': 'Der Meldende hat widersprochen',
            'objected:author': 'Der Autor hat widersprochen',
            'objection:upheld': 'Widerspruch entschieden: Entscheidung bestätigt',
            'objection:reversed': 'Widerspruch entschieden: Entscheidung aufgehoben',
        } as Record<string, string>,
        outcomes: {
            '': '',
            upheld: 'bestätigt',
            reversed: 'aufgehoben',
            superseded: 'durch eine spätere Entscheidung ersetzt',
        },
        overdue: (h: number) => `${h} h überfällig`,
        left: (h: number) => `noch ${h} h`,
        basis: 'Grundlage',
        law: 'Rechtswidriger Inhalt (das Gesetz)',
        terms: 'Verstößt gegen die Nutzungsbedingungen (Abschnitt 4)',
        ground: 'Grund',
        facts: 'Der Sachverhalt (der Autor liest das)',
        factsHint: 'Was im Text gegen das Gesetz oder die Bedingungen verstößt, in einfachen Worten.',
        hide: 'Ausblenden und Begründung senden',
        cancel: 'Abbrechen',
        history: 'Verlauf',
        title: 'Meldungen',
        subtitle: (days: number) =>
            `Meldungen zu Notizen, Kommentaren und Seiten. Meldende bleiben anonym. Entscheide innerhalb von ${days} Tagen.`,
        status: 'Status',
        open: (n: number) => `Offen · ${n}`,
        objected: (n: number) => `Widersprochen · ${n}`,
        hidden: (n: number) => `Ausgeblendet · ${n}`,
        dismissed: (n: number) => `Abgelehnt · ${n}`,
        none: 'Hier gibt es keine Meldungen.',
        kinds: { comment: 'Kommentar', page: 'Seite', note: 'Notiz' } as Record<string, string>,
        by: (author: string) => ` von @${author}`,
        byDeleted: ' von einem gelöschten Konto',
        signedOut: ' · abgemeldet gemeldet',
        where: (location: string) => `Wo: ${location}`,
        on: (title: string) => `Zu „${title}“ · `,
        reason: (reason: string) => `Grund: ${reason}`,
        goodFaith: ' · guter Glaube bestätigt',
        named: ' · Meldender hat Kontaktdaten hinterlassen',
        removed: ' · entfernt',
        deleted: (kind: string) =>
            ` · ${kind === 'comment' ? 'der Kommentar wurde' : kind === 'page' ? 'die Seite wurde' : 'die Notiz wurde'} inzwischen gelöscht`,
        lawBasis: 'Gesetz',
        termsBasis: 'Bedingungen',
        others: (n: number, kind: string) =>
            `${n} ${n === 1 ? 'weitere Meldung' : 'weitere Meldungen'} zu ${kind === 'comment' ? 'diesem Kommentar' : kind === 'page' ? 'dieser Seite' : 'dieser Notiz'}: Eine Entscheidung hier gilt auch für ${n === 1 ? 'sie' : 'diese'}.`,
        objectedBy: (author: boolean, decision: number) =>
            `${author ? 'Der Autor' : 'Der Meldende'} hat Entscheidung ${decision} widersprochen`,
        keep: 'Entscheidung beibehalten',
        showAgain: 'Aufheben: wieder zeigen',
        hideIt: 'Aufheben: ausblenden…',
        actOnIt: 'Handeln…',
        hideReport: 'Ausblenden…',
        dismiss: 'Ablehnen',
    },
};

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

/** Hours left until the app's own decision target, negative when past. */
function hoursLeft(from: string, within: number) {
    return Math.round((new Date(from).getTime() + within * 3600_000 - Date.now()) / 3600_000);
}

function Deadline({ from, within }: { from: string; within: number }) {
    const t = useTexts(texts);
    const left = hoursLeft(from, within);
    if (left < 0) {
        return <StatusBadge status="warn">{t.overdue(-left)}</StatusBadge>;
    }
    return <StatusBadge status={left < 24 ? 'warn' : 'ok'}>{t.left(left)}</StatusBadge>;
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
    const t = useTexts(texts);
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
                label={t.basis}
                options={[
                    { value: 'law', label: t.law },
                    { value: 'terms', label: t.terms },
                ]}
                value={basis}
                onChange={(e) => {
                    const next = e.target.value as 'law' | 'terms';
                    setBasis(next);
                    setGround(grounds[next][0]);
                }}
            />
            <SelectField
                label={t.ground}
                options={grounds[basis].map((g) => ({ value: g, label: g }))}
                value={ground}
                onChange={(e) => setGround(e.target.value)}
            />
            <TextArea
                label={t.facts}
                value={statement}
                maxLength={2000}
                rows={4}
                onChange={(e) => setStatement(e.target.value)}
                error={errors.statement ?? errors.ground}
                hint={t.factsHint}
            />
            <div className="app-buttons">
                <Button size="sm" variant="danger" onClick={submit}>
                    {t.hide}
                </Button>
                <Button size="sm" onClick={onCancel}>
                    {t.cancel}
                </Button>
            </div>
        </div>
    );
}

function History({ events: list }: { events: ReportEvent[] }) {
    const t = useTexts(texts);
    const format = useFormat();

    return (
        <details>
            <summary className="meta">{t.history}</summary>
            <ul className="app-stack app-stack--tight meta ng-muted">
                {list.map((e, i) => (
                    <li key={i}>
                        {format.dateTime(e.at)} · {t.events[e.kind] ?? e.kind}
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
    const t = useTexts(texts);
    const format = useFormat();
    const [hiding, setHiding] = useState<number | null>(null);
    const [reversing, setReversing] = useState<number | null>(null);
    const dismiss = (id: number) =>
        router.patch(`/admin/reports/${id}`, { action: 'dismiss' }, { preserveScroll: true });
    const decideObjection = (id: number, party: Objection['party'], outcome: 'upheld' | 'reversed') =>
        router.patch(`/admin/reports/${id}/objection`, { party, outcome }, { preserveScroll: true });

    return (
        <AdminShell title={t.title}>
            <PageHeader title={t.title} subtitle={t.subtitle(decideWithinHours / 24)} />
            <SegmentedControl
                label={t.status}
                options={[
                    { value: 'open', label: t.open(counts.open ?? 0) },
                    { value: 'objected', label: t.objected(counts.objected ?? 0) },
                    { value: 'hidden', label: t.hidden(counts.hidden ?? 0) },
                    { value: 'dismissed', label: t.dismissed(counts.dismissed ?? 0) },
                ]}
                value={status}
                onChange={(next) => router.get('/admin/reports', next === 'open' ? {} : { status: next })}
            />
            {reports.length === 0 ? (
                <Card>
                    <p className="body ng-muted">{t.none}</p>
                </Card>
            ) : (
                reports.map((r) => (
                    <Card key={r.id}>
                        <div className="app-cardtop">
                            <CardHeading as="h3">
                                {t.kinds[r.kind] ?? t.kinds.note}
                                {r.kind === 'page' ? '' : r.author ? t.by(r.author) : t.byDeleted}
                            </CardHeading>
                            <span className="meta ng-muted">
                                {format.dateTime(r.createdAt)}
                                {r.signedOut ? t.signedOut : ''}
                            </span>
                        </div>
                        <div className="app-stack app-stack--tight">
                            {r.text && <p className="body app-usertext">{r.text}</p>}
                            {r.location && <p className="meta app-usertext">{t.where(r.location)}</p>}
                            {r.explanation && <p className="body app-usertext ng-soft">“{r.explanation}”</p>}
                            <p className="meta ng-muted">
                                {r.itemTitle ? t.on(r.itemTitle) : ''}
                                {t.reason(r.reason)}
                                {r.goodFaith ? t.goodFaith : ''}
                                {r.named ? t.named : ''}
                                {r.removed ? t.removed : ''}
                                {r.deleted ? t.deleted(r.kind) : ''}
                            </p>
                            {r.status !== 'open' && r.basis && (
                                <p className="meta ng-muted">
                                    {r.basis === 'law' ? t.lawBasis : t.termsBasis}: {r.ground}. {r.statement}
                                </p>
                            )}
                            {r.others > 0 && <p className="meta ng-muted">{t.others(r.others, r.kind)}</p>}
                            {r.objections.map((o) => (
                                <div key={o.id} className="app-stack app-stack--tight">
                                    <p className="meta">
                                        {t.objectedBy(o.party === 'author', o.decision)} · {format.dateTime(o.at)}
                                        {o.outcome ? ` · ${t.outcomes[o.outcome]}` : ''}{' '}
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
                                                    {t.keep}
                                                </Button>
                                                <Button
                                                    size="sm"
                                                    onClick={() =>
                                                        r.status === 'hidden'
                                                            ? decideObjection(r.id, o.party, 'reversed')
                                                            : setReversing(o.id)
                                                    }
                                                >
                                                    {r.status === 'hidden' ? t.showAgain : t.hideIt}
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
                                                {r.kind === 'page' ? t.actOnIt : t.hideReport}
                                            </Button>
                                        )}
                                        <Button size="sm" onClick={() => dismiss(r.id)}>
                                            {t.dismiss}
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
