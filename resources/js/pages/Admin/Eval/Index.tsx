import { Button, Card, Chip, DataTable, PageHeader, SegmentedControl, StatTile, TextField } from '@ds';
import { Form, router } from '@inertiajs/react';

import { AdminShell } from '../../../components/AdminShell';
import { CardHeading, Lines, Row } from '../../../components/Layout';
import { TextLink } from '../../../components/TextLink';
import { useTexts } from '../../../lib/i18n';
import type { Candidate } from '../../../types/eval';

const texts = {
    en: {
        lists: {
            random: 'Daily sample',
            low_conf: 'Low confidence',
            disagreement: 'Disagreement',
            user_flag: 'Flagged by readers',
            search: 'Search',
        },
        article: 'Article',
        why: 'Why',
        language: 'Language',
        inEval: 'In the eval set',
        random: (n: number) => `${n} random scored articles a day, picked each morning.`,
        lowConf: (scorer: string) => `Articles ${scorer} routed to review: least sure first.`,
        disagreement: (shadow: string, active: string) =>
            `Articles two scorers scored (${shadow} shadows ${active}), the largest difference first.`,
        noShadow:
            'Articles two scorers scored, the largest difference first. No shadow scorer runs now; stored scores still show.',
        flagged:
            'Articles readers said were scored wrong (“The score seems wrong” on the Agent page), with their notes. Saving an entry clears the flags.',
        search: 'Scored articles whose title or source contains the words.',
        inSet: 'In the set',
        title: 'Eval',
        subtitle: (version: string) =>
            `Pick articles, score them yourself, and they join the eval set · rubric ${version}`,
        entriesButton: 'Eval entries',
        entries: 'Entries',
        rubric: (version: string) => `rubric ${version}`,
        dev: 'Dev split',
        devNote: 'for tuning prompts',
        test: 'Test split',
        testNote: 'for comparing scorers',
        candidates: 'Candidates',
        list: 'Candidate list',
        titleOrSource: 'Title or source',
        searchButton: 'Search',
        none: 'No articles in this list yet.',
    },
    de: {
        lists: {
            random: 'Tagesstichprobe',
            low_conf: 'Geringe Sicherheit',
            disagreement: 'Abweichung',
            user_flag: 'Von Lesern gemeldet',
            search: 'Suche',
        },
        article: 'Artikel',
        why: 'Warum',
        language: 'Sprache',
        inEval: 'Im Eval-Set',
        random: (n: number) => `${n} zufällige bewertete Artikel pro Tag, jeden Morgen ausgewählt.`,
        lowConf: (scorer: string) => `Artikel, die ${scorer} zur Prüfung geschickt hat: die unsichersten zuerst.`,
        disagreement: (shadow: string, active: string) =>
            `Artikel, die zwei Scorer bewertet haben (${shadow} läuft im Schatten von ${active}), die größte Abweichung zuerst.`,
        noShadow:
            'Artikel, die zwei Scorer bewertet haben, die größte Abweichung zuerst. Gerade läuft kein Schatten-Scorer; gespeicherte Werte erscheinen weiter.',
        flagged:
            'Artikel, die laut Lesern falsch bewertet wurden („Die Bewertung scheint falsch“ auf der Agent-Seite), mit ihren Notizen. Das Speichern eines Eintrags löscht die Meldungen.',
        search: 'Bewertete Artikel, deren Titel oder Quelle die Wörter enthält.',
        inSet: 'Im Set',
        title: 'Eval',
        subtitle: (version: string) =>
            `Wähl Artikel aus, bewerte sie selbst, dann kommen sie ins Eval-Set · Rubrik ${version}`,
        entriesButton: 'Eval-Einträge',
        entries: 'Einträge',
        rubric: (version: string) => `Rubrik ${version}`,
        dev: 'Dev-Split',
        devNote: 'zum Abstimmen der Prompts',
        test: 'Test-Split',
        testNote: 'zum Vergleichen der Scorer',
        candidates: 'Kandidaten',
        list: 'Kandidatenliste',
        titleOrSource: 'Titel oder Quelle',
        searchButton: 'Suchen',
        none: 'Noch keine Artikel in dieser Liste.',
    },
};

type Texts = (typeof texts)['en'];

interface Props {
    list: 'random' | 'low_conf' | 'disagreement' | 'user_flag' | 'search';
    q: string;
    candidates: Candidate[];
    activeScorer: string;
    shadowScorer: string;
    rubricVersion: string;
    entries: { total: number; dev: number; test: number };
    dailySample: number;
}

function explanation(props: Props, t: Texts): string {
    switch (props.list) {
        case 'random':
            return t.random(props.dailySample);
        case 'low_conf':
            return t.lowConf(props.activeScorer);
        case 'disagreement':
            return props.shadowScorer ? t.disagreement(props.shadowScorer, props.activeScorer) : t.noShadow;
        case 'user_flag':
            return t.flagged;
        default:
            return t.search;
    }
}

export default function Index(props: Props) {
    const { list, q, candidates, entries, rubricVersion } = props;
    const t = useTexts(texts);
    const lists = (['random', 'low_conf', 'disagreement', 'user_flag', 'search'] as const).map((value) => ({
        value,
        label: t.lists[value],
    }));
    const columns = [
        { key: 'article', label: t.article, width: 60 },
        { key: 'why', label: t.why },
        { key: 'language', label: t.language },
        { key: 'eval', label: t.inEval },
    ];

    const rows = candidates.map((c) => ({
        article: (
            <Lines>
                <TextLink href={`/admin/eval/items/${c.itemId}?origin=${list}`}>{c.title || c.url}</TextLink>
                <span className="meta ng-muted">{c.sourceTitle}</span>
            </Lines>
        ),
        why: c.detail,
        language: c.language || '–',
        eval: c.inEval ? <Chip tone="accent">{t.inSet}</Chip> : '–',
    }));

    return (
        <AdminShell title={t.title}>
            <PageHeader
                title={t.title}
                subtitle={t.subtitle(rubricVersion)}
                actions={<Button href="/admin/eval/entries">{t.entriesButton}</Button>}
            />
            <Row>
                <StatTile label={t.entries} value={entries.total} note={t.rubric(rubricVersion)} />
                <StatTile label={t.dev} value={entries.dev} note={t.devNote} />
                <StatTile label={t.test} value={entries.test} note={t.testNote} />
            </Row>
            <Card>
                <CardHeading>{t.candidates}</CardHeading>
                <div className="app-stack">
                    <SegmentedControl
                        label={t.list}
                        options={lists}
                        value={list}
                        onChange={(value) => router.get('/admin/eval', { list: value })}
                    />
                    <p className="body ng-muted">{explanation(props, t)}</p>
                    {list === 'search' && (
                        <Form action="/admin/eval" method="get">
                            <input type="hidden" name="list" value="search" />
                            <div className="app-searchrow">
                                <TextField name="q" label={t.titleOrSource} hideLabel defaultValue={q} />
                                <Button type="submit" icon="search">
                                    {t.searchButton}
                                </Button>
                            </div>
                        </Form>
                    )}
                </div>
            </Card>
            <Card padding="none">
                {candidates.length > 0 ? (
                    <DataTable columns={columns} rows={rows} minWidth={760} />
                ) : (
                    <p className="app-empty body">{t.none}</p>
                )}
            </Card>
        </AdminShell>
    );
}
