import { Button, Card, DataTable, PageHeader } from '@ds';
import { router, useForm } from '@inertiajs/react';
import type { FormEvent } from 'react';

import { AdminShell } from '../../../components/AdminShell';
import { CardHeading, Lines } from '../../../components/Layout';
import { Notice } from '../../../components/Notice';
import { labelText } from '../../../components/StreamTile';
import { TextArea } from '../../../components/TextArea';
import { TextInput } from '../../../components/TextInput';
import { TextLink } from '../../../components/TextLink';
import { useFormat } from '../../../lib/format';
import { useLocale, useTexts } from '../../../lib/i18n';
import type { Paginated } from '../../../types/admin';

interface Label {
    id: number;
    key: string;
    /** The English title. */
    title: string;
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

/** The label's title and description in one language. */
interface LabelText {
    language: string;
    title: string;
    description: string;
    /** "admin", the model that translated it, or "" (English, or not translated yet). */
    writtenBy: string;
    updatedAt: string | null;
}

interface Props {
    label: Label;
    /** One per language of the app, English (the label's own) first. */
    texts: LabelText[];
    /** Whether a model can translate labels. */
    translator: boolean;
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
        textsHeading: 'Titles and descriptions',
        title: 'Title',
        description: 'Description',
        sourceNote: 'The labeller reads the English description; it can’t change here.',
        byAdmin: 'Written by an admin',
        byModel: (model: string, when: string) => `Translated by ${model}, ${when}`,
        missing: 'Not translated yet: people see the English title.',
        noTranslator:
            'Not translated yet: people see the English title. No model can translate while its provider has no key.',
        save: 'Save',
        again: 'Translate again',
        confirmAgain: 'Replace this translation with a new one by the model?',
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
        textsHeading: 'Titel und Beschreibungen',
        title: 'Titel',
        description: 'Beschreibung',
        sourceNote: 'Das Sprachmodell, das labelt, liest die englische Beschreibung; sie lässt sich hier nicht ändern.',
        byAdmin: 'Von einem Admin geschrieben',
        byModel: (model: string, when: string) => `Übersetzt von ${model}, ${when}`,
        missing: 'Noch nicht übersetzt: Alle sehen den englischen Titel.',
        noTranslator:
            'Noch nicht übersetzt: Alle sehen den englischen Titel. Kein Modell kann übersetzen, solange sein Anbieter keinen Schlüssel hat.',
        save: 'Speichern',
        again: 'Neu übersetzen',
        confirmAgain: 'Diese Übersetzung durch eine neue vom Modell ersetzen?',
    },
};

type Texts = (typeof texts)['en'];

export default function Show({ label, texts: labelTexts, translator, mergedIntoId, articles, now }: Props) {
    const t = useTexts(texts);
    const { fromNow, count } = useFormat();
    const name = label.title || labelText(label.key);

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
            {!label.mergedInto && (
                <Card>
                    <CardHeading>{t.textsHeading}</CardHeading>
                    <div className="app-stack">
                        {labelTexts.map((text) => (
                            <TextForm
                                key={`${text.language}:${text.updatedAt ?? ''}:${text.title}`}
                                label={label}
                                text={text}
                                translator={translator}
                                now={now}
                                t={t}
                            />
                        ))}
                    </div>
                </Card>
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

/** The title and description in one language: English changes only its title, the others both, or are translated again. */
function TextForm({
    label,
    text,
    translator,
    now,
    t,
}: {
    label: Label;
    text: LabelText;
    translator: boolean;
    now: string;
    t: Texts;
}) {
    const locale = useLocale();
    const { fromNow } = useFormat();
    const source = text.language === 'en';
    const form = useForm({ title: text.title, description: text.description });
    const url = `/admin/labels/${label.id}/texts/${text.language}`;
    const language = new Intl.DisplayNames([locale], { type: 'language' }).of(text.language) ?? text.language;

    function submit(event: FormEvent) {
        event.preventDefault();
        form.put(url, { preserveScroll: true });
    }

    function again() {
        if (window.confirm(t.confirmAgain)) {
            router.delete(url, { preserveScroll: true });
        }
    }

    const status = source
        ? t.sourceNote
        : text.writtenBy === 'admin'
          ? t.byAdmin
          : text.writtenBy
            ? t.byModel(text.writtenBy, fromNow(text.updatedAt, now))
            : translator
              ? t.missing
              : t.noTranslator;

    return (
        <form className="app-stack app-stack--tight" onSubmit={submit}>
            <h3 className="label">{language}</h3>
            <TextInput
                label={t.title}
                lang={text.language}
                value={form.data.title}
                onChange={(e) => form.setData('title', e.target.value)}
                error={form.errors.title}
                maxLength={60}
                required
            />
            {source ? (
                <p className="body ng-soft" lang={text.language}>
                    {text.description}
                </p>
            ) : (
                <TextArea
                    label={t.description}
                    lang={text.language}
                    value={form.data.description}
                    onChange={(e) => form.setData('description', e.target.value)}
                    error={form.errors.description}
                    maxLength={400}
                    rows={2}
                    required
                />
            )}
            <p className="meta ng-muted">{status}</p>
            <div className="app-buttons">
                <Button type="submit" size="sm" disabled={form.processing || !form.isDirty}>
                    {t.save}
                </Button>
                {!source && text.writtenBy && translator && (
                    <Button type="button" size="sm" onClick={again}>
                        {t.again}
                    </Button>
                )}
            </div>
        </form>
    );
}
