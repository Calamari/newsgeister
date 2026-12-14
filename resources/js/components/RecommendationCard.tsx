import { Button, Card, Chip, Comment } from '@ds';
import { useState } from 'react';

import { request } from '../lib/http';
import { useLocale, useTexts } from '../lib/i18n';
import type { PublicStory, RecommendationCard as Rec, SocialComment } from '../types/social';
import { HandleAvatar, handleTone } from './HandleAvatar';
import { LinkedText } from './LinkedText';
import { storyTime, StreamTile } from './StreamTile';
import { StorySignals } from './StorySignals';

const texts = {
    en: {
        you: 'You',
        recommendedThis: 'recommended this',
        recommendsToYou: 'recommends this to you',
        recommends: 'recommends',
        public: 'Public',
        onlySent: 'Only the people it was sent to',
        new: 'New',
        removed: 'Removed by NewsGeister',
        report: 'Report',
        delete: 'Delete',
        addComment: 'Add a comment',
        post: 'Post',
    },
    de: {
        you: 'Du',
        recommendedThis: 'hast das empfohlen',
        recommendsToYou: 'empfiehlt dir das',
        recommends: 'empfiehlt',
        public: 'Öffentlich',
        onlySent: 'Nur für die Menschen, an die es ging',
        new: 'Neu',
        removed: 'Von NewsGeister entfernt',
        report: 'Melden',
        delete: 'Löschen',
        addComment: 'Kommentar schreiben',
        post: 'Senden',
    },
};

interface Props {
    rec: Rec;
    /** How the head reads: "recommends this to you" in the inbox. */
    context: 'inbox' | 'feed' | 'page';
    onReport?: (target: { recommendationId: number; commentId?: number }) => void;
    onRecommend?: (itemId: number) => void;
}

/** The public face of a story: source, date, title to the original, signals. No summary, no excerpt. */
export function PublicStoryBody({ item }: { item: PublicStory }) {
    const locale = useLocale();

    return (
        <div className="app-rec__story">
            <div className="meta ng-muted">
                <span className="ng-tile__source">{item.source}</span> · {storyTime(item.publishedAt, locale)}
            </div>
            <h3 className="tile-title-md app-rec__title">
                {item.url ? (
                    <a className="app-link" href={item.url} rel="noopener" target="_blank">
                        {item.title}
                    </a>
                ) : (
                    item.title
                )}
            </h3>
            <StorySignals signals={item.signals} />
        </div>
    );
}

/**
 * A recommendation as the Friends page and the public page show it: who
 * recommended it and when, the story (the full tile for friends and
 * recipients, the public face for everyone else), the note, and the comments
 * where the viewer may read them.
 */
export function RecommendationCard({ rec, context, onReport, onRecommend }: Props) {
    const t = useTexts(texts);
    const locale = useLocale();
    const [comments, setComments] = useState<SocialComment[] | null>(rec.comments ?? null);
    const [draft, setDraft] = useState('');
    const [error, setError] = useState('');
    const [posting, setPosting] = useState(false);

    const post = async () => {
        if (draft.trim() === '') {
            return;
        }
        setPosting(true);
        const answer = await request<{ comment: SocialComment }>('POST', `/recommendations/${rec.id}/comments`, {
            body: draft,
        });
        setPosting(false);
        if (answer.ok && answer.data) {
            setComments((list) => [...(list ?? []), answer.data!.comment]);
            setDraft('');
            setError('');
        } else {
            setError(answer.errors.body?.[0] ?? answer.message);
        }
    };
    const remove = async (id: number) => {
        const answer = await request('DELETE', `/comments/${id}`);
        if (answer.ok) {
            setComments((list) => (list ?? []).filter((c) => c.id !== id));
        }
    };

    const who = rec.mine ? t.you : `@${rec.from}`;
    const rest = rec.mine ? t.recommendedThis : context === 'inbox' ? t.recommendsToYou : t.recommends;

    return (
        <Card as="article" padding="none" className="app-rec">
            <div className="app-rec__head">
                <HandleAvatar handle={rec.from} />
                <div className="app-lines">
                    <p className="body">
                        <span className="body-strong">{who}</span> {rest}
                    </p>
                    <p className="meta ng-muted">
                        {storyTime(rec.at, locale)} · {rec.public ? t.public : t.onlySent}
                    </p>
                </div>
                {rec.unread && <Chip tone="accent">{t.new}</Chip>}
            </div>
            {rec.story ? (
                <StreamTile
                    story={rec.story}
                    variant="side"
                    agent={false}
                    onRecommend={onRecommend ? () => onRecommend(rec.story!.id) : undefined}
                />
            ) : (
                rec.item && <PublicStoryBody item={rec.item} />
            )}
            {(rec.note || rec.noteRemoved || comments !== null) && (
                <div className="app-rec__talk">
                    {(rec.note || rec.noteRemoved) && (
                        <div className="app-rec__note">
                            <Comment
                                who={`@${rec.from}`}
                                initial={rec.from.charAt(0).toUpperCase()}
                                tone={handleTone(rec.from)}
                            >
                                {rec.noteRemoved ? (
                                    <span className="ng-muted">{t.removed}</span>
                                ) : (
                                    <LinkedText text={rec.note} />
                                )}
                            </Comment>
                            {rec.canReport && onReport && (
                                <button
                                    type="button"
                                    className="app-textbutton meta"
                                    onClick={() => onReport({ recommendationId: rec.id })}
                                >
                                    {t.report}
                                </button>
                            )}
                        </div>
                    )}
                    {comments?.map((c) => (
                        <div key={c.id} className="app-rec__comment">
                            <Comment who={`@${c.who}`} initial={c.who.charAt(0).toUpperCase()} tone={handleTone(c.who)}>
                                {c.removed ? (
                                    <span className="ng-muted">{t.removed}</span>
                                ) : (
                                    <LinkedText text={c.body} />
                                )}
                            </Comment>
                            <span className="app-rec__commentactions">
                                {c.canDelete && (
                                    <button type="button" className="app-textbutton meta" onClick={() => remove(c.id)}>
                                        {t.delete}
                                    </button>
                                )}
                                {c.canReport && onReport && (
                                    <button
                                        type="button"
                                        className="app-textbutton meta"
                                        onClick={() => onReport({ recommendationId: rec.id, commentId: c.id })}
                                    >
                                        {t.report}
                                    </button>
                                )}
                            </span>
                        </div>
                    ))}
                    {rec.canComment && (
                        <form
                            className="app-searchrow"
                            onSubmit={(e) => {
                                e.preventDefault();
                                void post();
                            }}
                        >
                            <label className="ng-sr" htmlFor={`comment-${rec.id}`}>
                                {t.addComment}
                            </label>
                            <input
                                id={`comment-${rec.id}`}
                                className="ng-input body"
                                placeholder={t.addComment}
                                maxLength={1000}
                                value={draft}
                                onChange={(e) => setDraft(e.target.value)}
                            />
                            <Button type="submit" disabled={posting}>
                                {t.post}
                            </Button>
                        </form>
                    )}
                    {error && (
                        <p className="meta app-error" role="alert">
                            {error}
                        </p>
                    )}
                </div>
            )}
        </Card>
    );
}
