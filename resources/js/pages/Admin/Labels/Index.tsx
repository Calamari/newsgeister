import { Button, Card, DataTable, PageHeader, SelectField } from '@ds';
import { router, usePage } from '@inertiajs/react';
import { useState } from 'react';

import { AdminShell } from '../../../components/AdminShell';
import { CardHeading, Lines } from '../../../components/Layout';
import { Notice } from '../../../components/Notice';
import { labelText } from '../../../components/StreamTile';

interface Label {
    id: number;
    key: string;
    description: string;
    active: boolean;
    rubric: boolean;
    mergedInto: string;
    createdAt: string;
    backfillTotal: number;
    backfillDone: number;
    backfilling: boolean;
    /** How many people's rules asked for it; never who. */
    people: number;
    rules: number;
    stories: number;
}

interface Props {
    labels: Label[];
    /** The labeller's name, empty when none runs. */
    labeller: string;
    maxActive: number;
}

const columns = [
    { key: 'label', label: 'Label', width: 36 },
    { key: 'people', label: 'People', align: 'right' as const },
    { key: 'rules', label: 'Rules', align: 'right' as const },
    { key: 'stories', label: 'Stories, 30 days', align: 'right' as const },
    { key: 'status', label: 'Status' },
    { key: 'actions', label: 'Actions', width: 26 },
];

export default function Index({ labels, labeller, maxActive }: Props) {
    const { errors } = usePage<{ errors: Record<string, string> }>().props;
    const active = labels.filter((l) => l.active);

    return (
        <AdminShell title="Labels">
            <PageHeader
                title="Labels"
                subtitle={`${active.length} of at most ${maxActive} labels active · ${labeller ? `labelled by ${labeller}` : 'no labeller: without an Anthropic key no story gets labels'}`}
            />
            {(errors.active || errors.into) && <Notice status="warn">{errors.active || errors.into}</Notice>}
            <Card>
                <CardHeading>Global labels</CardHeading>
                <DataTable
                    columns={columns}
                    minWidth={820}
                    rows={labels.map((l) => ({
                        label: (
                            <Lines>
                                <span className="body-strong">{labelText(l.key)}</span>
                                <span className="meta ng-muted">{l.description}</span>
                            </Lines>
                        ),
                        people: l.people,
                        rules: l.rules,
                        stories: l.stories,
                        status: status(l),
                        actions: <Actions label={l} others={active.filter((o) => o.id !== l.id)} />,
                    }))}
                />
                <p className="meta ng-muted">
                    People counts how many people's rules asked for a label; who they are is not shown anywhere. A label
                    that is off is asked of no new story, and rules naming it match only the stories labelled before.
                </p>
            </Card>
        </AdminShell>
    );
}

function status(l: Label): string {
    if (l.mergedInto) {
        return `Merged into ${labelText(l.mergedInto)}`;
    }
    if (!l.active) {
        return 'Off';
    }
    if (l.backfilling) {
        return `Checking the last 7 days: ${l.backfillDone} of ${l.backfillTotal}`;
    }
    return l.rubric ? 'On · rubric' : 'On';
}

function Actions({ label, others }: { label: Label; others: Label[] }) {
    const [into, setInto] = useState(others[0]?.key ?? '');
    if (label.mergedInto) {
        return null;
    }
    const toggle = () => router.patch(`/admin/labels/${label.id}`, { active: !label.active }, { preserveScroll: true });
    const merge = () => {
        if (
            into &&
            window.confirm(`Merge ${labelText(label.key)} into ${labelText(into)}? Rules and stories move to it.`)
        ) {
            router.post(`/admin/labels/${label.id}/merges`, { into }, { preserveScroll: true });
        }
    };

    return (
        <div className="app-stack app-stack--tight">
            <Button size="sm" onClick={toggle}>
                {label.active ? 'Turn off' : 'Turn on'}
            </Button>
            {!label.rubric && others.length > 0 && (
                <div className="app-searchrow">
                    <SelectField
                        label="Merge into"
                        value={into}
                        onChange={(e) => setInto(e.target.value)}
                        options={others.map((o) => ({ value: o.key, label: labelText(o.key) }))}
                    />
                    <Button size="sm" onClick={merge}>
                        Merge
                    </Button>
                </div>
            )}
        </div>
    );
}
