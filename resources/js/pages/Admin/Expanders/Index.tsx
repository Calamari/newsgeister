import { Button, Card, DataTable, PageHeader } from '@ds';
import { useForm } from '@inertiajs/react';

import { AdminShell } from '../../../components/AdminShell';
import { CardHeading, Lines } from '../../../components/Layout';
import { ExpanderStatus } from '../../../components/SourceStatus';
import { TextLink } from '../../../components/TextLink';
import { useFormat } from '../../../lib/format';
import { useTexts } from '../../../lib/i18n';
import type { ExpanderSummary, SourceOption } from '../../../types/admin';
import { ExpanderSettingsFields, emptySettings } from '../../../components/ExpanderSettings';

const texts = {
    en: {
        title: 'Expanders',
        subtitle:
            'Scripts that turn a digest’s entries (a newsletter issue such as TLDR) into the articles it links to, and leave out sponsors and the like.',
        expander: 'Expander',
        sources: 'Sources',
        anySource: 'Any source',
        health: 'Health',
        kept: 'Kept, last runs',
        lastRun: 'Last run',
        off: 'No version switched on',
        none: 'No expanders yet. Create one below, then mark its source as a digest on the source’s page.',
        add: 'New expander',
        addNote:
            'It starts with the TLDR example as its first draft. Adapt it, or ask the assistant to write one from a stored issue.',
        create: 'Create',
    },
    de: {
        title: 'Expander',
        subtitle:
            'Skripte, die die Einträge eines Digests (eine Newsletter-Ausgabe wie TLDR) in die verlinkten Artikel aufteilen und Sponsoren und Ähnliches weglassen.',
        expander: 'Expander',
        sources: 'Quellen',
        anySource: 'Jede Quelle',
        health: 'Zustand',
        kept: 'Behalten, letzte Läufe',
        lastRun: 'Letzter Lauf',
        off: 'Keine Version eingeschaltet',
        none: 'Noch keine Expander. Leg unten einen an und markier dann seine Quelle auf ihrer Seite als Digest.',
        add: 'Neuer Expander',
        addNote:
            'Sein erster Entwurf ist das TLDR-Beispiel. Pass es an, oder lass den Assistenten eins aus einer gespeicherten Ausgabe schreiben.',
        create: 'Anlegen',
    },
};

interface Props {
    expanders: ExpanderSummary[];
    sources: SourceOption[];
    now: string;
}

export default function Index({ expanders, sources, now }: Props) {
    const t = useTexts(texts);
    const { fromNow } = useFormat();
    const form = useForm(emptySettings());

    const columns = [
        { key: 'expander', label: t.expander, width: 40 },
        { key: 'sources', label: t.sources },
        { key: 'health', label: t.health },
        { key: 'kept', label: t.kept },
        { key: 'lastRun', label: t.lastRun },
    ];
    const rows = expanders.map((e) => ({
        expander: (
            <Lines>
                <TextLink href={`/admin/expanders/${e.id}`}>{e.name}</TextLink>
                <span className="meta ng-muted app-break">
                    {[e.urlPattern, e.activeVersionId === null && t.off].filter(Boolean).join(' · ')}
                </span>
            </Lines>
        ),
        sources: e.sources.length > 0 ? e.sources.join(', ') : t.anySource,
        health: <ExpanderStatus value={e.health} />,
        kept: e.kept.length > 0 ? e.kept.join(' · ') : '–',
        lastRun: fromNow(e.lastRunAt, now),
    }));

    return (
        <AdminShell title={t.title}>
            <PageHeader title={t.title} subtitle={t.subtitle} />
            <Card>
                {expanders.length > 0 ? (
                    <DataTable columns={columns} rows={rows} minWidth={760} />
                ) : (
                    <p className="body ng-muted">{t.none}</p>
                )}
            </Card>
            <Card>
                <CardHeading>{t.add}</CardHeading>
                <p className="body ng-soft">{t.addNote}</p>
                <form
                    className="app-stack app-stack--tight"
                    onSubmit={(event) => {
                        event.preventDefault();
                        form.post('/admin/expanders');
                    }}
                >
                    <ExpanderSettingsFields form={form} sources={sources} />
                    <div className="app-buttons">
                        <Button type="submit" variant="primary" disabled={form.processing}>
                            {t.create}
                        </Button>
                    </div>
                </form>
            </Card>
        </AdminShell>
    );
}
