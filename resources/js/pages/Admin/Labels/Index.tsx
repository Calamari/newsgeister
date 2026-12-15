import { Button, Card, DataTable, PageHeader, SelectField } from '@ds';
import { router, usePage } from '@inertiajs/react';
import { useState } from 'react';

import { AdminShell } from '../../../components/AdminShell';
import { CardHeading, Lines } from '../../../components/Layout';
import { Notice } from '../../../components/Notice';
import { labelText } from '../../../components/StreamTile';
import { TextLink } from '../../../components/TextLink';
import { useTexts } from '../../../lib/i18n';

const texts = {
    en: {
        label: 'Label',
        people: 'People',
        rules: 'Rules',
        stories: 'Stories, 30 days',
        status: 'Status',
        actions: 'Actions',
        title: 'Labels',
        subtitle: (active: number, max: number, labeller: string) =>
            `${active} of at most ${max} labels active · ${labeller ? `labelled by ${labeller}` : 'no labeller: without an Anthropic key no story gets labels'}`,
        global: 'Global labels',
        note: 'People counts how many people’s rules asked for a label; who they are is not shown anywhere. A label that is off is asked of no new story, and rules naming it match only the stories labelled before.',
        merged: (into: string) => `Merged into ${into}`,
        off: 'Off',
        checking: (done: number, total: number) => `Checking the last 7 days: ${done} of ${total}`,
        onRubric: 'On · rubric',
        on: 'On',
        confirmMerge: (label: string, into: string) => `Merge ${label} into ${into}? Rules and stories move to it.`,
        turnOff: 'Turn off',
        turnOn: 'Turn on',
        mergeInto: 'Merge into',
        merge: 'Merge',
    },
    de: {
        label: 'Label',
        people: 'Personen',
        rules: 'Regeln',
        stories: 'Artikel, 30 Tage',
        status: 'Status',
        actions: 'Aktionen',
        title: 'Labels',
        subtitle: (active: number, max: number, labeller: string) =>
            `${active} von höchstens ${max} Labels aktiv · ${labeller ? `gelabelt von ${labeller}` : 'kein Labeller: Ohne Anthropic-Schlüssel bekommt kein Artikel Labels'}`,
        global: 'Globale Labels',
        note: 'Personen zählt, wie viele Menschen ein Label in ihren Regeln verlangt haben; wer sie sind, wird nirgends gezeigt. Ein ausgeschaltetes Label wird bei keinem neuen Artikel abgefragt, und Regeln damit treffen nur Artikel, die vorher gelabelt wurden.',
        merged: (into: string) => `Zusammengeführt mit ${into}`,
        off: 'Aus',
        checking: (done: number, total: number) => `Prüft die letzten 7 Tage: ${done} von ${total}`,
        onRubric: 'An · Rubrik',
        on: 'An',
        confirmMerge: (label: string, into: string) =>
            `${label} mit ${into} zusammenführen? Regeln und Artikel wandern dorthin.`,
        turnOff: 'Ausschalten',
        turnOn: 'Einschalten',
        mergeInto: 'Zusammenführen mit',
        merge: 'Zusammenführen',
    },
};

type Texts = (typeof texts)['en'];

interface Label {
    id: number;
    key: string;
    /** The English title. */
    title: string;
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

export default function Index({ labels, labeller, maxActive }: Props) {
    const t = useTexts(texts);
    const columns = [
        { key: 'label', label: t.label, width: 36 },
        { key: 'people', label: t.people, align: 'right' as const },
        { key: 'rules', label: t.rules, align: 'right' as const },
        { key: 'stories', label: t.stories, align: 'right' as const },
        { key: 'status', label: t.status },
        { key: 'actions', label: t.actions, width: 26 },
    ];
    const { errors } = usePage<{ errors: Record<string, string> }>().props;
    const active = labels.filter((l) => l.active);

    return (
        <AdminShell title={t.title}>
            <PageHeader title={t.title} subtitle={t.subtitle(active.length, maxActive, labeller)} />
            {(errors.active || errors.into) && <Notice status="warn">{errors.active || errors.into}</Notice>}
            <Card>
                <CardHeading>{t.global}</CardHeading>
                <DataTable
                    columns={columns}
                    minWidth={820}
                    rows={labels.map((l) => ({
                        label: (
                            <Lines>
                                <span className="body-strong">
                                    <TextLink href={`/admin/labels/${l.id}`}>{l.title || labelText(l.key)}</TextLink>
                                </span>
                                <span className="meta ng-muted">{l.description}</span>
                            </Lines>
                        ),
                        people: l.people,
                        rules: l.rules,
                        stories: l.stories,
                        status: status(l, t),
                        actions: <Actions label={l} others={active.filter((o) => o.id !== l.id)} />,
                    }))}
                />
                <p className="meta ng-muted">{t.note}</p>
            </Card>
        </AdminShell>
    );
}

function status(l: Label, t: Texts): string {
    if (l.mergedInto) {
        return t.merged(labelText(l.mergedInto));
    }
    if (!l.active) {
        return t.off;
    }
    if (l.backfilling) {
        return t.checking(l.backfillDone, l.backfillTotal);
    }
    return l.rubric ? t.onRubric : t.on;
}

function Actions({ label, others }: { label: Label; others: Label[] }) {
    const t = useTexts(texts);
    const [into, setInto] = useState(others[0]?.key ?? '');
    if (label.mergedInto) {
        return null;
    }
    const toggle = () => router.patch(`/admin/labels/${label.id}`, { active: !label.active }, { preserveScroll: true });
    const titleOf = (key: string) => others.find((o) => o.key === key)?.title || labelText(key);
    const merge = () => {
        if (into && window.confirm(t.confirmMerge(label.title || labelText(label.key), titleOf(into)))) {
            router.post(`/admin/labels/${label.id}/merges`, { into }, { preserveScroll: true });
        }
    };

    return (
        <div className="app-stack app-stack--tight">
            <Button size="sm" onClick={toggle}>
                {label.active ? t.turnOff : t.turnOn}
            </Button>
            {!label.rubric && others.length > 0 && (
                <div className="app-searchrow">
                    <SelectField
                        label={t.mergeInto}
                        value={into}
                        onChange={(e) => setInto(e.target.value)}
                        options={others.map((o) => ({ value: o.key, label: o.title || labelText(o.key) }))}
                    />
                    <Button size="sm" onClick={merge}>
                        {t.merge}
                    </Button>
                </div>
            )}
        </div>
    );
}
