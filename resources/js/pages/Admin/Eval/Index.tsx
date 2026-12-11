import { Button, Card, Chip, DataTable, PageHeader, SegmentedControl, StatTile, TextField } from '@ds';
import { Form, router } from '@inertiajs/react';

import { AdminShell } from '../../../components/AdminShell';
import { CardHeading, Lines, Row } from '../../../components/Layout';
import { TextLink } from '../../../components/TextLink';
import type { Candidate } from '../../../types/eval';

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

const lists = [
    { value: 'random', label: 'Daily sample' },
    { value: 'low_conf', label: 'Low confidence' },
    { value: 'disagreement', label: 'Disagreement' },
    { value: 'user_flag', label: 'Flagged by readers' },
    { value: 'search', label: 'Search' },
];

const columns = [
    { key: 'article', label: 'Article', width: 60 },
    { key: 'why', label: 'Why' },
    { key: 'language', label: 'Language' },
    { key: 'eval', label: 'In the eval set' },
];

function explanation(props: Props): string {
    switch (props.list) {
        case 'random':
            return `${props.dailySample} random scored articles a day, picked each morning.`;
        case 'low_conf':
            return `Articles ${props.activeScorer} routed to review: least sure first.`;
        case 'disagreement':
            return props.shadowScorer
                ? `Articles two scorers scored (${props.shadowScorer} shadows ${props.activeScorer}), the largest difference first.`
                : 'Articles two scorers scored, the largest difference first. No shadow scorer runs now; stored scores still show.';
        case 'user_flag':
            return 'Articles readers said were scored wrong ("The score seems wrong" on the Agent page), with their notes. Saving an entry clears the flags.';
        default:
            return 'Scored articles whose title or source contains the words.';
    }
}

export default function Index(props: Props) {
    const { list, q, candidates, entries, rubricVersion } = props;

    const rows = candidates.map((c) => ({
        article: (
            <Lines>
                <TextLink href={`/admin/eval/items/${c.itemId}?origin=${list}`}>{c.title || c.url}</TextLink>
                <span className="meta ng-muted">{c.sourceTitle}</span>
            </Lines>
        ),
        why: c.detail,
        language: c.language || '–',
        eval: c.inEval ? <Chip tone="accent">In the set</Chip> : '–',
    }));

    return (
        <AdminShell title="Eval">
            <PageHeader
                title="Eval"
                subtitle={`Pick articles, score them yourself, and they join the eval set · rubric ${rubricVersion}`}
                actions={<Button href="/admin/eval/entries">Eval entries</Button>}
            />
            <Row>
                <StatTile label="Entries" value={entries.total} note={`rubric ${rubricVersion}`} />
                <StatTile label="Dev split" value={entries.dev} note="for tuning prompts" />
                <StatTile label="Test split" value={entries.test} note="for comparing scorers" />
            </Row>
            <Card>
                <CardHeading>Candidates</CardHeading>
                <div className="app-stack">
                    <SegmentedControl
                        label="Candidate list"
                        options={lists}
                        value={list}
                        onChange={(value) => router.get('/admin/eval', { list: value })}
                    />
                    <p className="body ng-muted">{explanation(props)}</p>
                    {list === 'search' && (
                        <Form action="/admin/eval" method="get">
                            <input type="hidden" name="list" value="search" />
                            <div className="app-searchrow">
                                <TextField name="q" label="Title or source" hideLabel defaultValue={q} />
                                <Button type="submit" icon="search">
                                    Search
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
                    <p className="app-empty body">No articles in this list yet.</p>
                )}
            </Card>
        </AdminShell>
    );
}
