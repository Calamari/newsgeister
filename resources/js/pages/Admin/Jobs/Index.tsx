import { Button, Card, DataTable, PageHeader, StatusBadge, StatTile } from '@ds';
import { router, usePoll } from '@inertiajs/react';
import { useState } from 'react';

import { AdminShell } from '../../../components/AdminShell';
import { AdminTiles } from '../../../components/AdminTile';
import { Dialog } from '../../../components/Dialog';
import { CardHeading, Lines } from '../../../components/Layout';
import { useFormat } from '../../../lib/format';
import { useTexts } from '../../../lib/i18n';

interface Queue {
    queue: string;
    /** Can be taken now, also jobs whose worker lost its lease. */
    waiting: number;
    running: number;
    /** Due later: a delay, a backoff or a release. */
    delayed: number;
    oldestWaiting: string | null;
    /** How long the oldest waiting job has been due, in seconds; 0 when nothing waits. */
    oldestWaitSeconds: number;
    /** How long it may wait before the overview warns. */
    maxWaitSeconds: number;
    late: boolean;
    failed: number;
    failed24h: number;
}

interface Running {
    id: number;
    name: string;
    queue: string;
    attempt: number;
    startedAt: string;
    runningSeconds: number;
    /** How long one attempt may run before the worker stops it. */
    timeoutSeconds: number;
}

/** A failed job without its payload: the error's first line, addresses redacted. */
interface Failed {
    id: number;
    jobId: string;
    name: string;
    connection: string;
    queue: string;
    error: string;
    failedAt: string;
}

interface Task {
    name: string;
    /** Five-field cron expression, UTC. */
    expression: string;
    lastRun: {
        finishedAt: string;
        durationMs: number;
        succeeded: boolean;
        error: string;
        lastFailedAt: string | null;
    } | null;
}

interface Props {
    /** The queue whose failed jobs are shown; empty for all. */
    queue: string;
    /** The row id the failed jobs start below; 0 for the newest. */
    before: number;
    queues: Queue[];
    running: Running[];
    failed: { jobs: Failed[]; next: number };
    schedule: Task[];
}

type Confirm = { kind: 'forget'; job: Failed } | { kind: 'retry-all'; queue: Queue };

/** A running job is highlighted from this share of its timeout on. */
const nearTimeout = 0.75;

const texts = {
    en: {
        jobs: 'Jobs',
        subtitle: 'The queues and the scheduler. Updates every 5 seconds while this tab is open.',
        queue: 'Queue',
        waiting: 'Waiting',
        running: 'Running',
        delayed: 'Delayed',
        oldest: 'Oldest waiting',
        failedCounts: 'Failed (24 h / all)',
        job: 'Job',
        attempt: 'Attempt',
        started: 'Started',
        runningFor: 'Running for',
        failed: 'Failed',
        error: 'Error',
        task: 'Task',
        whenUtc: 'When (UTC)',
        lastRun: 'Last run',
        result: 'Result',
        over: (d: string) => `(over ${d})`,
        show: 'Show',
        retryAll: 'Retry all',
        retry: 'Retry',
        forget: 'Forget',
        of: (a: string, b: string) => `${a} of ${b}`,
        pastTimeout: 'past its timeout',
        unknown: 'unknown',
        took: (d: string) => `took ${d}`,
        notRecorded: 'not recorded yet',
        succeeded: 'Succeeded',
        lastFailed: (w: string) => `last failed ${w}`,
        waitingNote: 'can be taken now',
        runningNote: 'a worker holds them',
        delayedNote: 'due later',
        failedNote: 'in the last 24 hours',
        queues: 'Queues',
        queuesNote:
            'In the order workers take them. Done counts aren’t shown: the database queue deletes a job when it finishes and keeps no count.',
        runningNow: 'Running now',
        noneRunning: 'No job is running.',
        failedJobs: 'Failed jobs',
        failedOn: (q: string) => `Failed jobs on ${q}`,
        allQueues: 'All queues',
        noFailed: 'No failed jobs.',
        newest: 'Newest',
        older: 'Older',
        scheduler: 'Scheduler',
        forgetTitle: 'Forget this failed job?',
        retryAllTitle: 'Retry all failed jobs of this queue?',
        theJob: 'The job',
        forgetBody: (job: string, q: string) => `${job} on ${q} won’t run again; its row in failed_jobs is deleted.`,
        retryAllBody: (n: string, q: string) => `All ${n} failed jobs of the ${q} queue go back onto it, oldest first.`,
        cancel: 'Cancel',
        day: 'd',
    },
    de: {
        jobs: 'Jobs',
        subtitle: 'Die Warteschlangen und der Planer. Aktualisiert sich alle 5 Sekunden, solange dieser Tab offen ist.',
        queue: 'Warteschlange',
        waiting: 'Wartend',
        running: 'Laufend',
        delayed: 'Verzögert',
        oldest: 'Wartet am längsten',
        failedCounts: 'Fehlgeschlagen (24 h / alle)',
        job: 'Job',
        attempt: 'Versuch',
        started: 'Gestartet',
        runningFor: 'Läuft seit',
        failed: 'Fehlgeschlagen',
        error: 'Fehler',
        task: 'Aufgabe',
        whenUtc: 'Wann (UTC)',
        lastRun: 'Letzter Lauf',
        result: 'Ergebnis',
        over: (d: string) => `(über ${d})`,
        show: 'Anzeigen',
        retryAll: 'Alle wiederholen',
        retry: 'Wiederholen',
        forget: 'Vergessen',
        of: (a: string, b: string) => `${a} von ${b}`,
        pastTimeout: 'über dem Zeitlimit',
        unknown: 'unbekannt',
        took: (d: string) => `dauerte ${d}`,
        notRecorded: 'noch nicht erfasst',
        succeeded: 'Erfolgreich',
        lastFailed: (w: string) => `zuletzt fehlgeschlagen ${w}`,
        waitingNote: 'können jetzt genommen werden',
        runningNote: 'ein Worker hält sie',
        delayedNote: 'später fällig',
        failedNote: 'in den letzten 24 Stunden',
        queues: 'Warteschlangen',
        queuesNote:
            'In der Reihenfolge, in der Worker sie nehmen. Erledigte Jobs werden nicht gezählt: Die Datenbank-Warteschlange löscht einen Job, wenn er fertig ist, und zählt nicht mit.',
        runningNow: 'Läuft gerade',
        noneRunning: 'Gerade läuft kein Job.',
        failedJobs: 'Fehlgeschlagene Jobs',
        failedOn: (q: string) => `Fehlgeschlagene Jobs in ${q}`,
        allQueues: 'Alle Warteschlangen',
        noFailed: 'Keine fehlgeschlagenen Jobs.',
        newest: 'Neueste',
        older: 'Ältere',
        scheduler: 'Planer',
        forgetTitle: 'Diesen fehlgeschlagenen Job vergessen?',
        retryAllTitle: 'Alle fehlgeschlagenen Jobs dieser Warteschlange wiederholen?',
        theJob: 'Der Job',
        forgetBody: (job: string, q: string) =>
            `${job} in ${q} läuft nicht noch einmal; seine Zeile in failed_jobs wird gelöscht.`,
        retryAllBody: (n: string, q: string) =>
            `Alle ${n} fehlgeschlagenen Jobs der Warteschlange ${q} kommen zurück in sie, die ältesten zuerst.`,
        cancel: 'Abbrechen',
        day: 'Tg.',
    },
};

/** 45 s, 12 min, 3 h 5 min, 2 d 4 h. */
function durationIn(day: string) {
    return (seconds: number): string => {
        const s = Math.max(0, Math.round(seconds));
        if (s < 60) return `${s} s`;
        if (s < 3600) return `${Math.floor(s / 60)} min`;
        if (s < 86400) {
            const m = Math.floor((s % 3600) / 60);
            return m > 0 ? `${Math.floor(s / 3600)} h ${m} min` : `${Math.floor(s / 3600)} h`;
        }
        const h = Math.floor((s % 86400) / 3600);
        return h > 0 ? `${Math.floor(s / 86400)} ${day} ${h} h` : `${Math.floor(s / 86400)} ${day}`;
    };
}

/**
 * The queues and the scheduler: what waits, runs and failed, with Retry and
 * Forget on failed jobs. It reloads its numbers every 5 seconds while the
 * tab is visible. Job payloads are never shown: they can hold personal data.
 */
export default function Index({ queue, before, queues, running, failed, schedule }: Props) {
    const [confirm, setConfirm] = useState<Confirm | null>(null);
    const t = useTexts(texts);
    const format = useFormat();
    const number = format.number;
    const when = (iso: string) => format.dateTime(iso, { dateStyle: 'medium', timeStyle: 'medium' });
    const duration = durationIn(t.day);

    const queueColumns = [
        { key: 'queue', label: t.queue },
        { key: 'waiting', label: t.waiting, align: 'right' as const },
        { key: 'running', label: t.running, align: 'right' as const },
        { key: 'delayed', label: t.delayed, align: 'right' as const },
        { key: 'oldest', label: t.oldest },
        { key: 'failed', label: t.failedCounts, align: 'right' as const },
        { key: 'actions', label: '' },
    ];
    const runningColumns = [
        { key: 'name', label: t.job },
        { key: 'queue', label: t.queue },
        { key: 'attempt', label: t.attempt, align: 'right' as const },
        { key: 'started', label: t.started },
        { key: 'for', label: t.runningFor },
    ];
    const failedColumns = [
        { key: 'at', label: t.failed },
        { key: 'name', label: t.job },
        { key: 'queue', label: t.queue },
        { key: 'error', label: t.error },
        { key: 'actions', label: '' },
    ];
    const scheduleColumns = [
        { key: 'name', label: t.task },
        { key: 'expression', label: t.whenUtc },
        { key: 'last', label: t.lastRun },
        { key: 'result', label: t.result },
    ];
    usePoll(5000, { only: ['queues', 'running', 'failed', 'schedule'] }, { background: 'pause', mode: 'rest' });

    const page = (change: { queue?: string; before?: number }) => {
        const merged = { queue, before: 0, ...change };
        const params: Record<string, string | number> = {};
        if (merged.queue) params.queue = merged.queue;
        if (merged.before > 0) params.before = merged.before;
        router.get('/admin/jobs', params, { preserveScroll: true });
    };
    const retry = (job: Failed) => router.post(`/admin/jobs/failed/${job.jobId}/retries`, {}, { preserveScroll: true });
    const confirmed = () => {
        if (confirm?.kind === 'forget') {
            router.delete(`/admin/jobs/failed/${confirm.job.jobId}`, { preserveScroll: true });
        } else if (confirm?.kind === 'retry-all') {
            router.post(
                `/admin/jobs/queues/${encodeURIComponent(confirm.queue.queue)}/retries`,
                {},
                { preserveScroll: true },
            );
        }
        setConfirm(null);
    };

    const totals = queues.reduce(
        (sum, q) => ({
            waiting: sum.waiting + q.waiting,
            running: sum.running + q.running,
            delayed: sum.delayed + q.delayed,
            failed24h: sum.failed24h + q.failed24h,
        }),
        { waiting: 0, running: 0, delayed: 0, failed24h: 0 },
    );

    const queueRows = queues.map((q) => ({
        queue: q.queue,
        waiting: number(q.waiting),
        running: number(q.running),
        delayed: number(q.delayed),
        oldest:
            q.oldestWaiting === null ? (
                <span className="ng-muted">–</span>
            ) : q.late ? (
                <StatusBadge status="warn">{`${duration(q.oldestWaitSeconds)} ${t.over(duration(q.maxWaitSeconds))}`}</StatusBadge>
            ) : (
                duration(q.oldestWaitSeconds)
            ),
        failed: `${number(q.failed24h)} / ${number(q.failed)}`,
        actions:
            q.failed > 0 ? (
                <div className="app-buttons">
                    <Button size="sm" onClick={() => page({ queue: q.queue })}>
                        {t.show}
                    </Button>
                    <Button size="sm" onClick={() => setConfirm({ kind: 'retry-all', queue: q })}>
                        {t.retryAll}
                    </Button>
                </div>
            ) : null,
    }));

    const runningRows = running.map((j) => {
        const share = j.runningSeconds / j.timeoutSeconds;
        const text = t.of(duration(j.runningSeconds), duration(j.timeoutSeconds));
        return {
            name: j.name || <span className="ng-muted">{t.unknown}</span>,
            queue: j.queue,
            attempt: number(j.attempt),
            started: when(j.startedAt),
            for:
                share >= 1 ? (
                    <StatusBadge status="warn">{`${text}: ${t.pastTimeout}`}</StatusBadge>
                ) : share >= nearTimeout ? (
                    <StatusBadge status="warn">{text}</StatusBadge>
                ) : (
                    text
                ),
        };
    });

    const failedRows = failed.jobs.map((j) => ({
        at: when(j.failedAt),
        name: j.name || <span className="ng-muted">{t.unknown}</span>,
        queue: j.queue,
        error: <span className="meta app-break">{j.error}</span>,
        actions: (
            <div className="app-buttons">
                <Button size="sm" onClick={() => retry(j)}>
                    {t.retry}
                </Button>
                <Button size="sm" onClick={() => setConfirm({ kind: 'forget', job: j })}>
                    {t.forget}
                </Button>
            </div>
        ),
    }));

    const scheduleRows = schedule.map((task) => ({
        name: task.name,
        expression: <code className="meta">{task.expression}</code>,
        last: task.lastRun ? (
            <Lines>
                <span>{when(task.lastRun.finishedAt)}</span>
                <span className="meta ng-muted">{t.took(duration(task.lastRun.durationMs / 1000))}</span>
            </Lines>
        ) : (
            <span className="ng-muted">{t.notRecorded}</span>
        ),
        result: !task.lastRun ? null : task.lastRun.succeeded ? (
            <Lines>
                <StatusBadge status="ok">{t.succeeded}</StatusBadge>
                {task.lastRun.lastFailedAt && (
                    <span className="meta ng-muted">{t.lastFailed(when(task.lastRun.lastFailedAt))}</span>
                )}
            </Lines>
        ) : (
            <Lines>
                <StatusBadge status="warn">{t.failed}</StatusBadge>
                <span className="meta app-break">{task.lastRun.error}</span>
            </Lines>
        ),
    }));

    return (
        <AdminShell title={t.jobs}>
            <PageHeader title={t.jobs} subtitle={t.subtitle} />
            <AdminTiles>
                <StatTile label={t.waiting} value={number(totals.waiting)} note={t.waitingNote} />
                <StatTile label={t.running} value={number(totals.running)} note={t.runningNote} />
                <StatTile label={t.delayed} value={number(totals.delayed)} note={t.delayedNote} />
                <StatTile label={t.failed} value={number(totals.failed24h)} note={t.failedNote} />
            </AdminTiles>
            <Card>
                <CardHeading>{t.queues}</CardHeading>
                <div className="app-stack">
                    <p className="meta ng-muted">{t.queuesNote}</p>
                    <DataTable columns={queueColumns} rows={queueRows} minWidth={760} />
                </div>
            </Card>
            <Card>
                <CardHeading>{t.runningNow}</CardHeading>
                {running.length > 0 ? (
                    <DataTable columns={runningColumns} rows={runningRows} minWidth={720} />
                ) : (
                    <p className="body ng-muted">{t.noneRunning}</p>
                )}
            </Card>
            <Card>
                <CardHeading>{queue ? t.failedOn(queue) : t.failedJobs}</CardHeading>
                <div className="app-stack">
                    {queue && (
                        <div className="app-buttons">
                            <Button size="sm" onClick={() => page({ queue: '' })}>
                                {t.allQueues}
                            </Button>
                        </div>
                    )}
                    {failed.jobs.length > 0 ? (
                        <DataTable columns={failedColumns} rows={failedRows} minWidth={880} />
                    ) : (
                        <p className="body ng-muted">{t.noFailed}</p>
                    )}
                </div>
            </Card>
            {(before > 0 || failed.next > 0) && (
                <div className="app-buttons">
                    {before > 0 && <Button onClick={() => page({ before: 0 })}>{t.newest}</Button>}
                    {failed.next > 0 && <Button onClick={() => page({ before: failed.next })}>{t.older}</Button>}
                </div>
            )}
            <Card>
                <CardHeading>{t.scheduler}</CardHeading>
                <DataTable columns={scheduleColumns} rows={scheduleRows} minWidth={720} />
            </Card>
            <Dialog
                open={confirm !== null}
                title={confirm?.kind === 'forget' ? t.forgetTitle : t.retryAllTitle}
                onClose={() => setConfirm(null)}
            >
                <p className="body">
                    {confirm?.kind === 'forget'
                        ? t.forgetBody(confirm.job.name || t.theJob, confirm.job.queue)
                        : confirm?.kind === 'retry-all'
                          ? t.retryAllBody(number(confirm.queue.failed), confirm.queue.queue)
                          : null}
                </p>
                <div className="app-buttons">
                    <Button variant="primary" onClick={confirmed}>
                        {confirm?.kind === 'forget' ? t.forget : t.retryAll}
                    </Button>
                    <Button onClick={() => setConfirm(null)}>{t.cancel}</Button>
                </div>
            </Dialog>
        </AdminShell>
    );
}
