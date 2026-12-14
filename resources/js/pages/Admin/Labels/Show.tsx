import { Card, DataTable, PageHeader } from '@ds';

import { AdminShell } from '../../../components/AdminShell';
import { CardHeading, Lines } from '../../../components/Layout';
import { Notice } from '../../../components/Notice';
import { labelText } from '../../../components/StreamTile';
import { TextLink } from '../../../components/TextLink';
import { useFormat } from '../../../lib/format';
import { useTexts } from '../../../lib/i18n';
import type { Paginated } from '../../../types/admin';

interface Label {
    id: number;
    key: string;
    description: string;
    active: boolean;
    /** The key of the label it went into; empty unless merged. */
    mergedInto: string;
}

interface Article {
    id: number;
    title: string;
    url: string;
    sourceId: number;
    source: string;
    publishedAt: string | null;
    createdAt: string;
}

interface Props {
    label: Label;
    /** The id of the label it went into; 0 unless merged. */
    mergedIntoId: number;
    /** The stories with the label, newest first, a page at a time (?page=2). */
    articles: Paginated<Article>;
    now: string;
}

const texts = {
    en: {
        allLabels: 'All labels',
        off: 'Off',
        heading: 'Stories with this label',
        articleOne: 'story in all',
        articleMany: 'stories in all',
        page: (current: number, last: number) => `page ${current} of ${last}`,
        previous: 'Previous page',
        next: 'Next page',
        none: 'No story has this label yet.',
        merged: 'Merged into',
        mergedNote: 'Its stories now have that label.',
        article: 'Story',
        source: 'Source',
        published: 'Published',
    },
    de: {
        allLabels: 'Alle Labels',
        off: 'Aus',
        heading: 'Artikel mit diesem Label',
        articleOne: 'Artikel insgesamt',
        articleMany: 'Artikel insgesamt',
        page: (current: number, last: number) => `Seite ${current} von ${last}`,
        previous: 'Vorherige Seite',
        next: 'Nächste Seite',
        none: 'Noch kein Artikel hat dieses Label.',
        merged: 'Zusammengeführt mit',
        mergedNote: 'Seine Artikel tragen jetzt dieses Label.',
        article: 'Artikel',
        source: 'Quelle',
        published: 'Veröffentlicht',
    },
};

export default function Show({ label, mergedIntoId, articles, now }: Props) {
    const t = useTexts(texts);
    const { fromNow, count } = useFormat();
    const name = labelText(label.key);

    const columns = [
        { key: 'article', label: t.article, width: 55 },
        { key: 'source', label: t.source },
        { key: 'published', label: t.published },
    ];

    const rows = articles.data.map((a) => ({
        article: (
            <Lines>
                <TextLink href={a.url} external>
                    {a.title || a.url}
                </TextLink>
                <span className="meta ng-muted">#{a.id}</span>
            </Lines>
        ),
        source: <TextLink href={`/admin/sources/${a.sourceId}`}>{a.source}</TextLink>,
        published: fromNow(a.publishedAt ?? a.createdAt, now),
    }));

    return (
        <AdminShell title={name}>
            <PageHeader
                title={name}
                subtitle={
                    <>
                        <TextLink href="/admin/labels">{t.allLabels}</TextLink>
                        {label.description && ` · ${label.description}`}
                        {!label.active && !label.mergedInto && ` · ${t.off}`}
                    </>
                }
            />
            {label.mergedInto && (
                <Notice>
                    {t.merged}{' '}
                    {mergedIntoId ? (
                        <TextLink href={`/admin/labels/${mergedIntoId}`}>{labelText(label.mergedInto)}</TextLink>
                    ) : (
                        labelText(label.mergedInto)
                    )}
                    . {t.mergedNote}
                </Notice>
            )}
            <Card>
                <CardHeading>{t.heading}</CardHeading>
                {articles.total > 0 ? (
                    <>
                        <p className="meta ng-muted">
                            {count(articles.total, t.articleOne, t.articleMany)}
                            {articles.last_page > 1 && ` · ${t.page(articles.current_page, articles.last_page)}`}
                            {articles.prev_page_url && (
                                <>
                                    {' · '}
                                    <TextLink href={articles.prev_page_url}>{t.previous}</TextLink>
                                </>
                            )}
                            {articles.next_page_url && (
                                <>
                                    {' · '}
                                    <TextLink href={articles.next_page_url}>{t.next}</TextLink>
                                </>
                            )}
                        </p>
                        <DataTable columns={columns} rows={rows} minWidth={760} />
                    </>
                ) : (
                    <p className="body ng-muted">{t.none}</p>
                )}
            </Card>
        </AdminShell>
    );
}
