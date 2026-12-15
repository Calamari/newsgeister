import { Button, Card, Checkbox, Chip, DataTable, PageHeader, SegmentedControl, SelectField, StatusBadge } from '@ds';
import { router, useForm, usePage, usePoll } from '@inertiajs/react';
import { useEffect, useState } from 'react';

import { AdminShell } from '../../../components/AdminShell';
import { CodeArea, CodeBlock, ScriptDiff } from '../../../components/Code';
import { ExpanderSettingsFields, settingsOf } from '../../../components/ExpanderSettings';
import { FactList } from '../../../components/FactList';
import { CardHeading, Lines } from '../../../components/Layout';
import { Notice } from '../../../components/Notice';
import { ExpanderStatus, ItemStatus } from '../../../components/SourceStatus';
import { TextArea } from '../../../components/TextArea';
import { TextInput } from '../../../components/TextInput';
import { TextLink } from '../../../components/TextLink';
import { useFormat } from '../../../lib/format';
import { useTexts } from '../../../lib/i18n';
import type {
    DryLink,
    DryRun,
    ExpandedLink,
    ExpanderDraft,
    ExpanderSummary,
    ExpanderVersion,
    ExpansionRun,
    Paginated,
    SourceOption,
    StoredPage,
} from '../../../types/admin';

const texts = {
    en: {
        all: 'All expanders',
        delete: 'Delete',
        confirmDelete: (name: string) => `Delete the expander “${name}” with its versions? The articles it made stay.`,
        tabs: 'Expander',
        tabScript: 'Script',
        tabTry: 'Try it',
        tabRuns: 'Runs',
        tabAssistant: 'Assistant',
        lastError: (error: string) => `Last error: ${error}`,
        off: 'No version is switched on: matching digest pages fail until one is.',
        health: 'Health',
        active: 'Version switched on',
        none: 'None',
        lastRun: 'Last run',
        failures: 'Failures in a row',
        settings: 'Settings',
        save: 'Save',
        script: 'Script',
        version: 'Version',
        versionLabel: (v: ExpanderVersion, state: string, when: string) =>
            `#${v.id} · ${v.origin === 'assistant' ? 'assistant' : v.createdBy || 'admin'} · ${state} · ${when}`,
        on: 'switched on',
        tried: 'tried',
        untried: 'not tried yet',
        scriptHint: (steps: string, ms: string) =>
            `Starlark, a small dialect of Python. Each run may take ${steps} steps and ${ms} ms.`,
        note: 'Note on this version',
        noteHint: 'What changed, for the next admin.',
        saveVersion: 'Save as new version',
        switchOn: 'Switch this version on',
        isOn: 'This version is switched on.',
        saveFirst: 'Save your changes as a new version, then try it.',
        tryFirst: 'Try this version on a page before switching it on.',
        reference: 'What a script can use',
        example: 'The worked example (TLDR)',
        tryHeading: 'Try a version on a page',
        tryNote:
            'A dry run: it saves nothing and changes no article. It reads a stored digest page, or fetches an address now, and shows what the pipeline would keep.',
        page: 'Stored page',
        pickPage: 'None: fetch the address below',
        pageLabel: (p: StoredPage, state: string) => `${p.title || p.url} · ${p.sourceTitle} · ${state}`,
        noPages: 'No digest pages are stored yet. Mark the source as a digest, or enter an address.',
        url: 'Or an address',
        urlHint: 'The page’s full address, starting with https://.',
        run: 'Run',
        result: (title: string) => `Result: ${title}`,
        summary: (kept: number, dropped: number, steps: string, ms: number) =>
            `${kept} kept · ${dropped} dropped · ${steps} steps · ${ms} ms`,
        failed: 'The script failed',
        kept: 'Kept',
        dropped: 'Dropped',
        link: 'Link',
        section: 'Section',
        reason: 'Reason',
        stored: 'Stored already',
        output: 'Printed',
        runsHeading: 'Runs',
        runsCount: (n: number) => (n === 1 ? '1 run' : `${n} runs`),
        pageOf: (page: number, of: number) => ` · page ${page} of ${of}`,
        previous: 'Previous page',
        next: 'Next page',
        noRuns: 'No runs yet.',
        failedPages: (n: number) =>
            n === 1 ? '1 digest page failed and is held back.' : `${n} digest pages failed and are held back.`,
        runFailed: 'Run failed pages again',
        digestPage: 'Digest page',
        outcome: 'Outcome',
        keptNew: 'Kept (new)',
        cost: 'Steps · time',
        when: 'When',
        outcomes: { expanded: 'Expanded', failed: 'Failed', empty: 'Kept nothing' },
        details: 'Links',
        reasons: {
            self: 'the page itself',
            repeat: 'repeated',
            'same-site': 'the digest’s own site',
            invalid: 'not a web address',
            'too many': 'too many links',
        } as Record<string, string>,
        assistantOff:
            'The assistant’s model is not configured on this server (an Anthropic key), so it can’t write drafts.',
        askHeading: 'Ask the assistant',
        askNote:
            'It writes a script from the pages you pick, tries it on them up to three times and saves the result as a draft version. Nothing is switched on: read the changes, try them, then switch them on yourself.',
        kinds: 'What to do',
        write: 'Write a new script',
        adapt: 'Adapt a version',
        adaptVersion: 'Version to adapt',
        instruction: 'What it should do',
        instructionHint:
            'Such as “keep every article, drop sponsors and job ads” or “also drop the Quick Links section”.',
        pages: 'Pages to read (up to 3)',
        layoutChanged: 'The layout changed',
        layoutText:
            'The page’s layout changed: the script fails or keeps nothing now. Adapt it to the new layout and keep what it kept before.',
        ask: 'Write a draft',
        drafts: 'Drafts',
        noDrafts: 'No drafts yet.',
        draftTitle: (d: ExpanderDraft) => (d.kind === 'write' ? 'New script' : `Adapting #${d.baseVersionId ?? '?'}`),
        writing: 'Writing…',
        done: (id: number | null) => (id ? `Draft #${id}` : 'Done'),
        draftFailed: 'Failed',
        draftMeta: (by: string, when: string, rounds: number) =>
            `${by} · ${when} · ${rounds === 1 ? '1 round' : `${rounds} rounds`}`,
        keepsFewer: 'It keeps fewer links than the last good runs did. Check that it doesn’t drop articles.',
        changes: (base: number | null) => (base ? `Changes against #${base}` : 'The script'),
        openInEditor: 'Open in the editor',
        tryIt: 'Try it',
    },
    de: {
        all: 'Alle Expander',
        delete: 'Löschen',
        confirmDelete: (name: string) =>
            `Den Expander „${name}“ mit seinen Versionen löschen? Die Artikel, die er erzeugt hat, bleiben.`,
        tabs: 'Expander',
        tabScript: 'Skript',
        tabTry: 'Ausprobieren',
        tabRuns: 'Läufe',
        tabAssistant: 'Assistent',
        lastError: (error: string) => `Letzter Fehler: ${error}`,
        off: 'Keine Version ist eingeschaltet: Passende Digest-Seiten schlagen fehl, bis eine eingeschaltet ist.',
        health: 'Zustand',
        active: 'Eingeschaltete Version',
        none: 'Keine',
        lastRun: 'Letzter Lauf',
        failures: 'Fehler in Folge',
        settings: 'Einstellungen',
        save: 'Speichern',
        script: 'Skript',
        version: 'Version',
        versionLabel: (v: ExpanderVersion, state: string, when: string) =>
            `#${v.id} · ${v.origin === 'assistant' ? 'Assistent' : v.createdBy || 'Admin'} · ${state} · ${when}`,
        on: 'eingeschaltet',
        tried: 'ausprobiert',
        untried: 'noch nicht ausprobiert',
        scriptHint: (steps: string, ms: string) =>
            `Starlark, ein kleiner Python-Dialekt. Jeder Lauf darf ${steps} Schritte und ${ms} ms brauchen.`,
        note: 'Notiz zu dieser Version',
        noteHint: 'Was sich geändert hat, für die nächste Admin.',
        saveVersion: 'Als neue Version speichern',
        switchOn: 'Diese Version einschalten',
        isOn: 'Diese Version ist eingeschaltet.',
        saveFirst: 'Speicher deine Änderungen als neue Version und probier sie dann aus.',
        tryFirst: 'Probier diese Version an einer Seite aus, bevor du sie einschaltest.',
        reference: 'Was ein Skript benutzen kann',
        example: 'Das ausgearbeitete Beispiel (TLDR)',
        tryHeading: 'Eine Version an einer Seite ausprobieren',
        tryNote:
            'Ein Probelauf: Er speichert nichts und ändert keinen Artikel. Er liest eine gespeicherte Digest-Seite oder ruft jetzt eine Adresse ab und zeigt, was die Pipeline behalten würde.',
        page: 'Gespeicherte Seite',
        pickPage: 'Keine: die Adresse unten abrufen',
        pageLabel: (p: StoredPage, state: string) => `${p.title || p.url} · ${p.sourceTitle} · ${state}`,
        noPages: 'Noch keine Digest-Seiten gespeichert. Markier die Quelle als Digest oder gib eine Adresse ein.',
        url: 'Oder eine Adresse',
        urlHint: 'Die vollständige Adresse der Seite, beginnend mit https://.',
        run: 'Ausführen',
        result: (title: string) => `Ergebnis: ${title}`,
        summary: (kept: number, dropped: number, steps: string, ms: number) =>
            `${kept} behalten · ${dropped} weggelassen · ${steps} Schritte · ${ms} ms`,
        failed: 'Das Skript ist fehlgeschlagen',
        kept: 'Behalten',
        dropped: 'Weggelassen',
        link: 'Link',
        section: 'Abschnitt',
        reason: 'Grund',
        stored: 'Schon gespeichert',
        output: 'Ausgegeben',
        runsHeading: 'Läufe',
        runsCount: (n: number) => (n === 1 ? '1 Lauf' : `${n} Läufe`),
        pageOf: (page: number, of: number) => ` · Seite ${page} von ${of}`,
        previous: 'Vorherige Seite',
        next: 'Nächste Seite',
        noRuns: 'Noch keine Läufe.',
        failedPages: (n: number) =>
            n === 1
                ? '1 Digest-Seite ist fehlgeschlagen und wird zurückgehalten.'
                : `${n} Digest-Seiten sind fehlgeschlagen und werden zurückgehalten.`,
        runFailed: 'Fehlgeschlagene Seiten erneut ausführen',
        digestPage: 'Digest-Seite',
        outcome: 'Ergebnis',
        keptNew: 'Behalten (neu)',
        cost: 'Schritte · Zeit',
        when: 'Wann',
        outcomes: { expanded: 'Aufgeteilt', failed: 'Fehlgeschlagen', empty: 'Nichts behalten' },
        details: 'Links',
        reasons: {
            self: 'die Seite selbst',
            repeat: 'wiederholt',
            'same-site': 'die eigene Website des Digests',
            invalid: 'keine Web-Adresse',
            'too many': 'zu viele Links',
        } as Record<string, string>,
        assistantOff:
            'Das Modell des Assistenten ist auf diesem Server nicht eingerichtet (ein Anthropic-Schlüssel), daher kann er keine Entwürfe schreiben.',
        askHeading: 'Den Assistenten fragen',
        askNote:
            'Er schreibt ein Skript aus den Seiten, die du wählst, probiert es bis zu dreimal daran aus und speichert das Ergebnis als Entwurfsversion. Eingeschaltet wird nichts: Lies die Änderungen, probier sie aus und schalte sie dann selbst ein.',
        kinds: 'Was tun',
        write: 'Neues Skript schreiben',
        adapt: 'Eine Version anpassen',
        adaptVersion: 'Anzupassende Version',
        instruction: 'Was es tun soll',
        instructionHint:
            'Etwa „jeden Artikel behalten, Sponsoren und Stellenanzeigen weglassen“ oder „auch den Abschnitt Quick Links weglassen“.',
        pages: 'Zu lesende Seiten (bis zu 3)',
        layoutChanged: 'Das Layout hat sich geändert',
        layoutText:
            'Das Layout der Seite hat sich geändert: Das Skript schlägt jetzt fehl oder behält nichts. Pass es an das neue Layout an und behalte, was es vorher behalten hat.',
        ask: 'Entwurf schreiben',
        drafts: 'Entwürfe',
        noDrafts: 'Noch keine Entwürfe.',
        draftTitle: (d: ExpanderDraft) =>
            d.kind === 'write' ? 'Neues Skript' : `Anpassung von #${d.baseVersionId ?? '?'}`,
        writing: 'Schreibt …',
        done: (id: number | null) => (id ? `Entwurf #${id}` : 'Fertig'),
        draftFailed: 'Fehlgeschlagen',
        draftMeta: (by: string, when: string, rounds: number) =>
            `${by} · ${when} · ${rounds === 1 ? '1 Runde' : `${rounds} Runden`}`,
        keepsFewer: 'Er behält weniger Links als die letzten guten Läufe. Prüf, dass er keine Artikel weglässt.',
        changes: (base: number | null) => (base ? `Änderungen gegenüber #${base}` : 'Das Skript'),
        openInEditor: 'Im Editor öffnen',
        tryIt: 'Ausprobieren',
    },
};

type Texts = (typeof texts)['en'];
type Tab = 'script' | 'try' | 'runs' | 'assistant';

interface Props {
    expander: ExpanderSummary;
    /** The newest versions first. */
    versions: ExpanderVersion[];
    /** Stored digest pages the expander's pattern matches, newest first. */
    pages: StoredPage[];
    failedPages: number;
    runs: Paginated<ExpansionRun>;
    /** The articles each expanded run made, by the digest item's id. */
    links: Record<number, ExpandedLink[]>;
    drafts: ExpanderDraft[];
    sources: SourceOption[];
    example: string;
    reference: string;
    assistant: boolean;
    maxSteps: number;
    timeoutMs: number;
    now: string;
}

function firstTab(url: string): Tab {
    const query = new URLSearchParams(url.split('?')[1] ?? '');
    const tab = query.get('tab');
    if (tab === 'script' || tab === 'try' || tab === 'runs' || tab === 'assistant') {
        return tab;
    }

    return query.has('runs') ? 'runs' : 'script';
}

function versionState(v: ExpanderVersion, expander: ExpanderSummary, t: Texts): string {
    if (v.id === expander.activeVersionId) {
        return t.on;
    }

    return v.triedAt ? t.tried : t.untried;
}

export default function Show(props: Props) {
    const { expander, versions } = props;
    const t = useTexts(texts);
    const page = usePage();
    const [tab, setTab] = useState<Tab>(() => firstTab(page.url));
    const [selected, setSelected] = useState<number | null>(expander.activeVersionId ?? versions[0]?.id ?? null);
    const [tryVersion, setTryVersion] = useState<number | null>(selected);
    const [dryRun, setDryRun] = useState<DryRun | null>(null);
    const { flash } = page;

    // Flash data comes once, with the response to a save or a dry run; it
    // is read here, where the tabs' switching can't read it twice.
    useEffect(() => {
        if (typeof flash.version === 'number') {
            setSelected(flash.version);
        }
    }, [flash.version]);
    useEffect(() => {
        if (flash.dryRun) {
            setDryRun(flash.dryRun as DryRun);
        }
    }, [flash.dryRun]);

    const openVersion = (id: number, where: Tab) => {
        if (where === 'try') {
            setTryVersion(id);
        } else {
            setSelected(id);
        }
        setTab(where);
    };

    return (
        <AdminShell title={expander.name}>
            <PageHeader
                title={expander.name}
                subtitle={<TextLink href="/admin/expanders">{t.all}</TextLink>}
                actions={
                    <Button
                        onClick={() => {
                            if (window.confirm(t.confirmDelete(expander.name))) {
                                router.delete(`/admin/expanders/${expander.id}`);
                            }
                        }}
                    >
                        {t.delete}
                    </Button>
                }
            />

            {expander.activeVersionId === null && <Notice status="warn">{t.off}</Notice>}
            {expander.lastError && <Notice status="warn">{t.lastError(expander.lastError)}</Notice>}

            <SegmentedControl
                label={t.tabs}
                value={tab}
                onChange={(value) => setTab(value as Tab)}
                options={[
                    { value: 'script', label: t.tabScript },
                    { value: 'try', label: t.tabTry },
                    { value: 'runs', label: t.tabRuns },
                    { value: 'assistant', label: t.tabAssistant },
                ]}
            />

            {tab === 'script' && <ScriptTab {...props} selected={selected} onSelect={setSelected} />}
            {tab === 'try' && <TryTab {...props} version={tryVersion} onVersion={setTryVersion} result={dryRun} />}
            {tab === 'runs' && <RunsTab {...props} />}
            {tab === 'assistant' && <AssistantTab {...props} onOpen={openVersion} />}
        </AdminShell>
    );
}

function ScriptTab({
    expander,
    versions,
    sources,
    example,
    reference,
    maxSteps,
    timeoutMs,
    now,
    selected,
    onSelect,
}: Props & { selected: number | null; onSelect: (id: number) => void }) {
    const t = useTexts(texts);
    const { fromNow, number } = useFormat();
    const { errors } = usePage<{ errors: Record<string, string> }>().props;
    const settings = useForm(settingsOf(expander));
    const version = versions.find((v) => v.id === selected);
    const script = useForm({ script: version?.script ?? example, note: '' });
    const edited = script.data.script !== (version?.script ?? example);

    useEffect(() => {
        script.setData({ script: version?.script ?? example, note: '' });
        // Only a different version replaces what is in the editor.
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [version?.id]);

    const reason =
        version?.id === expander.activeVersionId ? t.isOn : edited ? t.saveFirst : !version?.triedAt ? t.tryFirst : '';

    return (
        <>
            <Card>
                <CardHeading>{t.settings}</CardHeading>
                <FactList
                    facts={[
                        { label: t.health, value: <ExpanderStatus value={expander.health} /> },
                        { label: t.active, value: expander.activeVersionId ? `#${expander.activeVersionId}` : t.none },
                        { label: t.lastRun, value: fromNow(expander.lastRunAt, now) },
                        { label: t.failures, value: expander.consecutiveFailures },
                    ]}
                />
                <form
                    className="app-stack app-stack--tight"
                    onSubmit={(event) => {
                        event.preventDefault();
                        settings.patch(`/admin/expanders/${expander.id}`, { preserveScroll: true });
                    }}
                >
                    <ExpanderSettingsFields form={settings} sources={sources} />
                    <div className="app-buttons">
                        <Button type="submit" disabled={settings.processing || !settings.isDirty}>
                            {t.save}
                        </Button>
                    </div>
                </form>
            </Card>

            <Card>
                <CardHeading>{t.script}</CardHeading>
                <form
                    className="app-stack app-stack--tight"
                    onSubmit={(event) => {
                        event.preventDefault();
                        script.post(`/admin/expanders/${expander.id}/versions`, { preserveScroll: true });
                    }}
                >
                    {versions.length > 0 && (
                        <SelectField
                            label={t.version}
                            value={String(selected ?? '')}
                            onChange={(e) => onSelect(Number(e.target.value))}
                            options={versions.map((v) => ({
                                value: String(v.id),
                                label: t.versionLabel(v, versionState(v, expander, t), fromNow(v.createdAt, now)),
                            }))}
                        />
                    )}
                    {version?.note && <p className="meta ng-muted app-usertext">{version.note}</p>}
                    <CodeArea
                        label={t.script}
                        hint={t.scriptHint(number(maxSteps), number(timeoutMs))}
                        value={script.data.script}
                        onChange={(e) => script.setData('script', e.target.value)}
                        error={script.errors.script}
                        rows={24}
                    />
                    {edited && (
                        <TextInput
                            label={t.note}
                            hint={t.noteHint}
                            value={script.data.note}
                            onChange={(e) => script.setData('note', e.target.value)}
                            error={script.errors.note}
                            maxLength={500}
                        />
                    )}
                    {errors.version && (
                        <p className="meta" role="alert">
                            {errors.version}
                        </p>
                    )}
                    <div className="app-buttons">
                        <Button type="submit" variant="primary" disabled={script.processing || !edited}>
                            {t.saveVersion}
                        </Button>
                        <Button
                            disabled={!version || reason !== ''}
                            onClick={() =>
                                version &&
                                router.post(
                                    `/admin/expanders/${expander.id}/versions/${version.id}/activation`,
                                    {},
                                    { preserveScroll: true },
                                )
                            }
                        >
                            {t.switchOn}
                        </Button>
                        {reason && <span className="meta ng-muted">{reason}</span>}
                    </div>
                </form>
            </Card>

            <Card>
                <details>
                    <summary className="label">{t.reference}</summary>
                    <CodeBlock label={t.reference}>{reference}</CodeBlock>
                </details>
                <details>
                    <summary className="label">{t.example}</summary>
                    <CodeBlock label={t.example}>{example}</CodeBlock>
                </details>
            </Card>
        </>
    );
}

function LinkCell({ link }: { link: DryLink }) {
    return (
        <Lines>
            <TextLink href={link.url} external>
                {link.title || link.url}
            </TextLink>
            {link.title && <span className="meta ng-muted app-break">{link.url}</span>}
            {link.teaser && <span className="meta ng-soft">{link.teaser}</span>}
        </Lines>
    );
}

function TryTab({
    expander,
    versions,
    pages,
    now,
    version,
    onVersion,
    result,
}: Props & { version: number | null; onVersion: (id: number) => void; result: DryRun | null }) {
    const t = useTexts(texts);
    const { fromNow, number } = useFormat();
    const form = useForm({ version: version ?? 0, item: pages[0]?.itemId ?? 0, url: '' });

    useEffect(() => {
        if (version) {
            form.setData('version', version);
        }
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [version]);

    const reason = (link: DryLink) => (link.reason ? (t.reasons[link.reason] ?? link.reason) : '–');

    return (
        <>
            <Card>
                <CardHeading>{t.tryHeading}</CardHeading>
                <p className="body ng-soft">{t.tryNote}</p>
                <form
                    className="app-stack app-stack--tight"
                    onSubmit={(event) => {
                        event.preventDefault();
                        form.post(`/admin/expanders/${expander.id}/dry-runs`, { preserveScroll: true });
                    }}
                >
                    <SelectField
                        label={t.version}
                        value={String(form.data.version)}
                        onChange={(e) => onVersion(Number(e.target.value))}
                        options={versions.map((v) => ({
                            value: String(v.id),
                            label: t.versionLabel(v, versionState(v, expander, t), fromNow(v.createdAt, now)),
                        }))}
                    />
                    {form.errors.version && (
                        <p className="meta" role="alert">
                            {form.errors.version}
                        </p>
                    )}
                    {pages.length > 0 ? (
                        <SelectField
                            label={t.page}
                            value={String(form.data.item)}
                            onChange={(e) => form.setData('item', Number(e.target.value))}
                            options={[
                                ...pages.map((p) => ({
                                    value: String(p.itemId),
                                    label: t.pageLabel(p, fromNow(p.createdAt, now)),
                                })),
                                { value: '0', label: t.pickPage },
                            ]}
                        />
                    ) : (
                        <p className="meta ng-muted">{t.noPages}</p>
                    )}
                    {form.errors.item && (
                        <p className="meta" role="alert">
                            {form.errors.item}
                        </p>
                    )}
                    {form.data.item === 0 && (
                        <TextInput
                            label={t.url}
                            hint={t.urlHint}
                            type="url"
                            value={form.data.url}
                            onChange={(e) => form.setData('url', e.target.value)}
                            error={form.errors.url}
                        />
                    )}
                    <div className="app-buttons">
                        <Button type="submit" variant="primary" disabled={form.processing || !form.data.version}>
                            {t.run}
                        </Button>
                    </div>
                </form>
            </Card>

            {result && (
                <Card>
                    <CardHeading>{t.result(result.title || result.url)}</CardHeading>
                    <p className="meta ng-muted">
                        {t.summary(result.kept.length, result.dropped.length, number(result.steps), result.durationMs)}
                    </p>
                    {result.error && (
                        <>
                            <Notice status="warn">{t.failed}</Notice>
                            <CodeBlock label={t.failed}>{result.error}</CodeBlock>
                        </>
                    )}
                    {result.kept.length > 0 && (
                        <>
                            <CardHeading as="h3">{t.kept}</CardHeading>
                            <DataTable
                                columns={[
                                    { key: 'link', label: t.link, width: 70 },
                                    { key: 'section', label: t.section },
                                ]}
                                rows={result.kept.map((link) => ({
                                    link: <LinkCell link={link} />,
                                    section: (
                                        <Lines>
                                            {link.section || '–'}
                                            {link.known && <Chip>{t.stored}</Chip>}
                                        </Lines>
                                    ),
                                }))}
                                minWidth={640}
                            />
                        </>
                    )}
                    {result.dropped.length > 0 && (
                        <>
                            <CardHeading as="h3">{t.dropped}</CardHeading>
                            <DataTable
                                columns={[
                                    { key: 'link', label: t.link, width: 70 },
                                    { key: 'reason', label: t.reason },
                                ]}
                                rows={result.dropped.map((link) => ({
                                    link: <LinkCell link={link} />,
                                    reason: reason(link),
                                }))}
                                minWidth={640}
                            />
                        </>
                    )}
                    {result.output.length > 0 && (
                        <>
                            <CardHeading as="h3">{t.output}</CardHeading>
                            <CodeBlock label={t.output}>{result.output.join('\n')}</CodeBlock>
                        </>
                    )}
                </Card>
            )}
        </>
    );
}

function RunsTab({ expander, runs, links, failedPages, now }: Props) {
    const t = useTexts(texts);
    const { fromNow, number } = useFormat();
    const { errors } = usePage<{ errors: Record<string, string> }>().props;

    const rows = runs.data.map((run) => ({
        page: (
            <Lines>
                <TextLink href={run.itemUrl} external>
                    {run.itemTitle || run.itemUrl}
                </TextLink>
                <span className="meta ng-muted app-break">
                    {[`#${run.itemId}`, run.sourceTitle, run.versionId && `v#${run.versionId}`, run.error]
                        .filter(Boolean)
                        .join(' · ')}
                </span>
                {((links[run.itemId]?.length ?? 0) > 0 || run.dropped.length > 0) && (
                    <details>
                        <summary className="meta">{t.details}</summary>
                        <ul className="app-stack app-stack--tight meta">
                            {(links[run.itemId] ?? []).map((link) => (
                                <li key={link.id}>
                                    <span className="app-inline">
                                        <ItemStatus value={link.state} />
                                        <TextLink href={link.url} external>
                                            {link.title || link.url}
                                        </TextLink>
                                    </span>
                                    {link.section && <span className="ng-muted"> · {link.section}</span>}
                                </li>
                            ))}
                            {run.dropped.map((link, i) => (
                                <li key={`d${i}`} className="ng-muted">
                                    {t.dropped}: {link.title || link.url}
                                    {link.reason && ` · ${t.reasons[link.reason] ?? link.reason}`}
                                </li>
                            ))}
                        </ul>
                    </details>
                )}
            </Lines>
        ),
        outcome: (
            <StatusBadge status={run.outcome === 'expanded' ? 'ok' : 'warn'}>{t.outcomes[run.outcome]}</StatusBadge>
        ),
        kept: `${run.kept} (${run.newItems})`,
        dropped: run.dropped.length,
        cost: `${number(run.steps)} · ${run.durationMs} ms`,
        when: fromNow(run.ranAt, now),
    }));

    return (
        <>
            {failedPages > 0 && (
                <Card padding="sm">
                    <div className="app-buttons">
                        <StatusBadge status="warn">{t.failedPages(failedPages)}</StatusBadge>
                        <Button
                            size="sm"
                            disabled={expander.activeVersionId === null}
                            onClick={() =>
                                router.post(`/admin/expanders/${expander.id}/runs`, {}, { preserveScroll: true })
                            }
                        >
                            {t.runFailed}
                        </Button>
                    </div>
                    {errors.version && (
                        <p className="meta" role="alert">
                            {errors.version}
                        </p>
                    )}
                </Card>
            )}
            <Card>
                <CardHeading>{t.runsHeading}</CardHeading>
                {runs.total > 0 ? (
                    <>
                        <p className="meta ng-muted">
                            {t.runsCount(runs.total)}
                            {runs.last_page > 1 && t.pageOf(runs.current_page, runs.last_page)}
                            {runs.prev_page_url && (
                                <>
                                    {' · '}
                                    <TextLink href={runs.prev_page_url}>{t.previous}</TextLink>
                                </>
                            )}
                            {runs.next_page_url && (
                                <>
                                    {' · '}
                                    <TextLink href={runs.next_page_url}>{t.next}</TextLink>
                                </>
                            )}
                        </p>
                        <DataTable
                            columns={[
                                { key: 'page', label: t.digestPage, width: 45 },
                                { key: 'outcome', label: t.outcome },
                                { key: 'kept', label: t.keptNew, align: 'right' as const },
                                { key: 'dropped', label: t.dropped, align: 'right' as const },
                                { key: 'cost', label: t.cost, align: 'right' as const },
                                { key: 'when', label: t.when },
                            ]}
                            rows={rows}
                            minWidth={880}
                        />
                    </>
                ) : (
                    <p className="body ng-muted">{t.noRuns}</p>
                )}
            </Card>
        </>
    );
}

interface DraftForm {
    kind: 'write' | 'adapt';
    instruction: string;
    items: number[];
    version: number;
}

function AssistantTab({
    expander,
    versions,
    pages,
    drafts,
    assistant,
    now,
    onOpen,
}: Props & { onOpen: (id: number, where: Tab) => void }) {
    const t = useTexts(texts);
    const { fromNow } = useFormat();
    const latest = expander.activeVersionId ?? versions[0]?.id ?? 0;
    const form = useForm<DraftForm>({
        kind: versions.length > 1 ? 'adapt' : 'write',
        instruction: '',
        items: pages.slice(0, 1).map((p) => p.itemId),
        version: latest,
    });
    const pending = drafts.some((d) => d.status === 'pending');
    const { start, stop } = usePoll(3000, { only: ['drafts', 'versions'] }, { autoStart: false });

    useEffect(() => {
        if (pending) {
            start();
        } else {
            stop();
        }

        return stop;
    }, [pending, start, stop]);

    const toggle = (id: number, on: boolean) =>
        form.setData('items', on ? [...form.data.items, id] : form.data.items.filter((i) => i !== id));

    const layoutChanged = () => {
        const failedFirst = [...pages].sort((a, b) => Number(b.state === 'failed') - Number(a.state === 'failed'));
        form.setData({
            kind: 'adapt',
            version: latest,
            instruction: t.layoutText,
            items: failedFirst.slice(0, 3).map((p) => p.itemId),
        });
    };

    const byId = (id: number | null) => versions.find((v) => v.id === id);

    return (
        <>
            {!assistant && <Notice status="warn">{t.assistantOff}</Notice>}
            <Card>
                <CardHeading>{t.askHeading}</CardHeading>
                <p className="body ng-soft">{t.askNote}</p>
                <form
                    className="app-stack app-stack--tight"
                    onSubmit={(event) => {
                        event.preventDefault();
                        form.post(`/admin/expanders/${expander.id}/drafts`, { preserveScroll: true });
                    }}
                >
                    <div className="app-buttons">
                        <SegmentedControl
                            label={t.kinds}
                            value={form.data.kind}
                            onChange={(value) => form.setData('kind', value as DraftForm['kind'])}
                            options={[
                                { value: 'write', label: t.write },
                                { value: 'adapt', label: t.adapt },
                            ]}
                        />
                        {expander.activeVersionId !== null && (
                            <Button size="sm" onClick={layoutChanged}>
                                {t.layoutChanged}
                            </Button>
                        )}
                    </div>
                    {form.data.kind === 'adapt' && versions.length > 0 && (
                        <SelectField
                            label={t.adaptVersion}
                            value={String(form.data.version)}
                            onChange={(e) => form.setData('version', Number(e.target.value))}
                            options={versions.map((v) => ({
                                value: String(v.id),
                                label: t.versionLabel(v, versionState(v, expander, t), fromNow(v.createdAt, now)),
                            }))}
                        />
                    )}
                    {form.errors.version && (
                        <p className="meta" role="alert">
                            {form.errors.version}
                        </p>
                    )}
                    <TextArea
                        label={t.instruction}
                        hint={t.instructionHint}
                        value={form.data.instruction}
                        onChange={(e) => form.setData('instruction', e.target.value)}
                        error={form.errors.instruction}
                        rows={3}
                        maxLength={2000}
                    />
                    <fieldset className="app-fieldset">
                        <legend className="label">{t.pages}</legend>
                        {pages.length === 0 && <p className="meta ng-muted">{t.noPages}</p>}
                        {pages.map((p) => {
                            const on = form.data.items.includes(p.itemId);

                            return (
                                <Checkbox
                                    key={p.itemId}
                                    label={p.title || p.url}
                                    description={`${p.sourceTitle} · ${fromNow(p.createdAt, now)}`}
                                    checked={on}
                                    disabled={!on && form.data.items.length >= 3}
                                    onChange={(e) => toggle(p.itemId, e.target.checked)}
                                />
                            );
                        })}
                        {form.errors.items && (
                            <p className="meta" role="alert">
                                {form.errors.items}
                            </p>
                        )}
                    </fieldset>
                    <div className="app-buttons">
                        <Button
                            type="submit"
                            variant="primary"
                            disabled={!assistant || pending || form.processing || form.data.items.length === 0}
                        >
                            {t.ask}
                        </Button>
                    </div>
                </form>
            </Card>

            <Card>
                <CardHeading>{t.drafts}</CardHeading>
                {drafts.length === 0 && <p className="body ng-muted">{t.noDrafts}</p>}
                {drafts.map((d) => {
                    const version = byId(d.versionId);
                    const base = byId(d.baseVersionId) ?? byId(expander.activeVersionId);

                    return (
                        <div key={d.id} className="app-stack app-stack--tight">
                            <div className="app-buttons">
                                <span className="label">{t.draftTitle(d)}</span>
                                {d.status === 'pending' && <StatusBadge status="agent">{t.writing}</StatusBadge>}
                                {d.status === 'done' && <StatusBadge status="ok">{t.done(d.versionId)}</StatusBadge>}
                                {d.status === 'failed' && <StatusBadge status="warn">{t.draftFailed}</StatusBadge>}
                            </div>
                            <p className="meta ng-muted">
                                {t.draftMeta(d.requestedBy, fromNow(d.createdAt, now), d.rounds)}
                            </p>
                            {d.instruction && <p className="body app-usertext">{d.instruction}</p>}
                            {d.error && <p className="meta app-usertext">{d.error}</p>}
                            {version && (
                                <>
                                    {version.note && <p className="body ng-soft app-usertext">{version.note}</p>}
                                    {version.keepsFewer && <Notice status="warn">{t.keepsFewer}</Notice>}
                                    <details open={d === drafts[0]}>
                                        <summary className="meta">{t.changes(base?.id ?? null)}</summary>
                                        <ScriptDiff
                                            before={base?.script ?? ''}
                                            after={version.script}
                                            label={t.changes(base?.id ?? null)}
                                        />
                                    </details>
                                    <div className="app-buttons">
                                        <Button size="sm" onClick={() => onOpen(version.id, 'script')}>
                                            {t.openInEditor}
                                        </Button>
                                        <Button size="sm" onClick={() => onOpen(version.id, 'try')}>
                                            {t.tryIt}
                                        </Button>
                                    </div>
                                </>
                            )}
                        </div>
                    );
                })}
            </Card>
        </>
    );
}
