import { Button, Card, DataTable, PageHeader, StatusBadge, StatTile } from '@ds';
import { router, usePoll } from '@inertiajs/react';
import { useState } from 'react';

import { AdminShell } from '../../../components/AdminShell';
import { AdminTiles } from '../../../components/AdminTile';
import { Dialog } from '../../../components/Dialog';
import { CardHeading, Lines } from '../../../components/Layout';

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
    now: string;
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

const number = (n: number) => n.toLocaleString('en');

const when = (iso: string) =>
    new Intl.DateTimeFormat('en-GB', { dateStyle: 'medium', timeStyle: 'medium' }).format(new Date(iso));

/** 45 s, 12 min, 3 h 5 min, 2 d 4 h. */
function duration(seconds: number): string {
    const s = Math.max(0, Math.round(seconds));
    if (s < 60) return `${s} s`;
    if (s < 3600) return `${Math.floor(s / 60)} min`;
    if (s < 86400) {
        const m = Math.floor((s % 3600) / 60);
        return m > 0 ? `${Math.floor(s / 3600)} h ${m} min` : `${Math.floor(s / 3600)} h`;
    }
    const h = Math.floor((s % 86400) / 3600);
    return h > 0 ? `${Math.floor(s / 86400)} d ${h} h` : `${Math.floor(s / 86400)} d`;
}

const queueColumns = [
    { key: 'queue', label: 'Queue' },
    { key: 'waiting', label: 'Waiting', align: 'right' as const },
    { key: 'running', label: 'Running', align: 'right' as const },
    { key: 'delayed', label: 'Delayed', align: 'right' as const },
    { key: 'oldest', label: 'Oldest waiting' },
    { key: 'failed', label: 'Failed (24 h / all)', align: 'right' as const },
    { key: 'actions', label: '' },
];

const runningColumns = [
    { key: 'name', label: 'Job' },
    { key: 'queue', label: 'Queue' },
    { key: 'attempt', label: 'Attempt', align: 'right' as const },
    { key: 'started', label: 'Started' },
    { key: 'for', label: 'Running for' },
];

const failedColumns = [
    { key: 'at', label: 'Failed' },
    { key: 'name', label: 'Job' },
    { key: 'queue', label: 'Queue' },
    { key: 'error', label: 'Error' },
    { key: 'actions', label: '' },
];

const scheduleColumns = [
    { key: 'name', label: 'Task' },
    { key: 'expression', label: 'When (UTC)' },
    { key: 'last', label: 'Last run' },
    { key: 'result', label: 'Result' },
];

/**
 * The queues and the scheduler: what waits, runs and failed, with Retry and
 * Forget on failed jobs. It reloads its numbers every 5 seconds while the
 * tab is visible. Job payloads are never shown: they can hold personal data.
 */
export default function Index({ queue, before, queues, running, failed, schedule }: Props) {
    const [confirm, setConfirm] = useState<Confirm | null>(null);
    usePoll(5000, { only: ['now', 'queues', 'running', 'failed', 'schedule'] }, { background: 'pause', mode: 'rest' });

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
                <StatusBadge status="warn">{`${duration(q.oldestWaitSeconds)} (over ${duration(q.maxWaitSeconds)})`}</StatusBadge>
            ) : (
                duration(q.oldestWaitSeconds)
            ),
        failed: `${number(q.failed24h)} / ${number(q.failed)}`,
        actions:
            q.failed > 0 ? (
                <div className="app-buttons">
                    <Button size="sm" onClick={() => page({ queue: q.queue })}>
                        Show
                    </Button>
                    <Button size="sm" onClick={() => setConfirm({ kind: 'retry-all', queue: q })}>
                        Retry all
                    </Button>
                </div>
            ) : null,
    }));

    const runningRows = running.map((j) => {
        const share = j.runningSeconds / j.timeoutSeconds;
        const text = `${duration(j.runningSeconds)} of ${duration(j.timeoutSeconds)}`;
        return {
            name: j.name || <span className="ng-muted">unknown</span>,
            queue: j.queue,
            attempt: number(j.attempt),
            started: when(j.startedAt),
            for:
                share >= 1 ? (
                    <StatusBadge status="warn">{`${text}: past its timeout`}</StatusBadge>
                ) : share >= nearTimeout ? (
                    <StatusBadge status="warn">{text}</StatusBadge>
                ) : (
                    text
                ),
        };
    });

    const failedRows = failed.jobs.map((j) => ({
        at: when(j.failedAt),
        name: j.name || <span className="ng-muted">unknown</span>,
        queue: j.queue,
        error: <span className="meta app-break">{j.error}</span>,
        actions: (
            <div className="app-buttons">
                <Button size="sm" onClick={() => retry(j)}>
                    Retry
                </Button>
                <Button size="sm" onClick={() => setConfirm({ kind: 'forget', job: j })}>
                    Forget
                </Button>
            </div>
        ),
    }));

    const scheduleRows = schedule.map((t) => ({
        name: t.name,
        expression: <code className="meta">{t.expression}</code>,
        last: t.lastRun ? (
            <Lines>
                <span>{when(t.lastRun.finishedAt)}</span>
                <span className="meta ng-muted">took {duration(t.lastRun.durationMs / 1000)}</span>
            </Lines>
        ) : (
            <span className="ng-muted">not recorded yet</span>
        ),
        result: !t.lastRun ? null : t.lastRun.succeeded ? (
            <Lines>
                <StatusBadge status="ok">Succeeded</StatusBadge>
                {t.lastRun.lastFailedAt && (
                    <span className="meta ng-muted">last failed {when(t.lastRun.lastFailedAt)}</span>
                )}
            </Lines>
        ) : (
            <Lines>
                <StatusBadge status="warn">Failed</StatusBadge>
                <span className="meta app-break">{t.lastRun.error}</span>
            </Lines>
        ),
    }));

    return (
        <AdminShell title="Jobs">
            <PageHeader
                title="Jobs"
                subtitle="The queues and the scheduler. Updates every 5 seconds while this tab is open."
            />
            <AdminTiles>
                <StatTile label="Waiting" value={number(totals.waiting)} note="can be taken now" />
                <StatTile label="Running" value={number(totals.running)} note="a worker holds them" />
                <StatTile label="Delayed" value={number(totals.delayed)} note="due later" />
                <StatTile label="Failed" value={number(totals.failed24h)} note="in the last 24 hours" />
            </AdminTiles>
            <Card>
                <CardHeading>Queues</CardHeading>
                <div className="app-stack">
                    <p className="meta ng-muted">
                        In the order workers take them. Done counts aren’t shown: the database queue deletes a job when
                        it finishes and keeps no count.
                    </p>
                    <DataTable columns={queueColumns} rows={queueRows} minWidth={760} />
                </div>
            </Card>
            <Card>
                <CardHeading>Running now</CardHeading>
                {running.length > 0 ? (
                    <DataTable columns={runningColumns} rows={runningRows} minWidth={720} />
                ) : (
                    <p className="body ng-muted">No job is running.</p>
                )}
            </Card>
            <Card>
                <CardHeading>{queue ? `Failed jobs on ${queue}` : 'Failed jobs'}</CardHeading>
                <div className="app-stack">
                    {queue && (
                        <div className="app-buttons">
                            <Button size="sm" onClick={() => page({ queue: '' })}>
                                All queues
                            </Button>
                        </div>
                    )}
                    {failed.jobs.length > 0 ? (
                        <DataTable columns={failedColumns} rows={failedRows} minWidth={880} />
                    ) : (
                        <p className="body ng-muted">No failed jobs.</p>
                    )}
                </div>
            </Card>
            {(before > 0 || failed.next > 0) && (
                <div className="app-buttons">
                    {before > 0 && <Button onClick={() => page({ before: 0 })}>Newest</Button>}
                    {failed.next > 0 && <Button onClick={() => page({ before: failed.next })}>Older</Button>}
                </div>
            )}
            <Card>
                <CardHeading>Scheduler</CardHeading>
                <DataTable columns={scheduleColumns} rows={scheduleRows} minWidth={720} />
            </Card>
            <Dialog
                open={confirm !== null}
                title={confirm?.kind === 'forget' ? 'Forget this failed job?' : 'Retry all failed jobs of this queue?'}
                onClose={() => setConfirm(null)}
            >
                <p className="body">
                    {confirm?.kind === 'forget'
                        ? `${confirm.job.name || 'The job'} on ${confirm.job.queue} won’t run again; its row in failed_jobs is deleted.`
                        : confirm?.kind === 'retry-all'
                          ? `All ${number(confirm.queue.failed)} failed jobs of the ${confirm.queue.queue} queue go back onto it, oldest first.`
                          : null}
                </p>
                <div className="app-buttons">
                    <Button variant="primary" onClick={confirmed}>
                        {confirm?.kind === 'forget' ? 'Forget' : 'Retry all'}
                    </Button>
                    <Button onClick={() => setConfirm(null)}>Cancel</Button>
                </div>
            </Dialog>
        </AdminShell>
    );
}
