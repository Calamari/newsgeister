import { useTexts } from '../lib/i18n';
import type { StreamStory } from '../types/stream';
import { COVER_SIZES, StoryCover } from './StoryCover';
import { StoryActions, StoryMeta, StreamTile } from './StreamTile';
import { StorySignals } from './StorySignals';

const texts = { en: { why: 'Why?' }, de: { why: 'Warum?' } };

interface Props {
    stories: StreamStory[];
    showWhyEverywhere?: boolean;
    tileRef?: (element: HTMLElement | null) => void;
    onRecommend?: (itemId: number) => void;
}

/**
 * Even grid (paid): every story in a tall tile of the same size, three to a
 * row, best first; one column on narrow screens.
 */
export function StreamGrid({ stories, showWhyEverywhere, tileRef, onRecommend }: Props) {
    return (
        <div className="app-grid">
            {stories.map((story) => (
                <StreamTile
                    key={story.id}
                    story={story}
                    variant="tall"
                    showWhyEverywhere={showWhyEverywhere}
                    tileRef={tileRef}
                    onRecommend={onRecommend}
                />
            ))}
        </div>
    );
}

interface ListProps extends Props {
    /**
     * The lead story of each block of seven: like Mosaic's biggest tile, it
     * shows "Why?" even when "Show Why everywhere" is off. Without it, every
     * seventh story from the first.
     */
    leads?: number[];
}

/**
 * Compact list (paid): one row per story with a small cover, the title, the
 * signals and the actions, in the stream tiles' card; on narrow screens the
 * signals and actions go below the title. "Why?" shows by Mosaic's rule:
 * on the lead story of each block, or everywhere when the setting says so.
 */
export function StreamList({ stories, showWhyEverywhere, leads, tileRef, onRecommend }: ListProps) {
    const t = useTexts(texts);
    const lead = (story: StreamStory, i: number) => (leads ? leads.includes(story.id) : i % 7 === 0);

    return (
        <div className="app-list">
            {stories.map((story, i) => (
                <article key={story.id} ref={tileRef} data-story={story.id} className="app-list__row">
                    <div className="app-list__cover">
                        <StoryCover
                            storyId={story.id}
                            image={story.image}
                            srcSet={story.imageSrcset}
                            sizes={COVER_SIZES.list}
                            side
                        />
                    </div>
                    <div className="app-list__body">
                        <StoryMeta story={story} />
                        <h2 className="ng-tile__title tile-title-sm">
                            <a href={`/items/${story.id}/open`}>{story.title}</a>
                        </h2>
                        {(showWhyEverywhere || lead(story, i)) && story.why !== '' && (
                            <p className="meta ng-soft">
                                <span className="ng-why">{t.why} </span>
                                {story.why}
                            </p>
                        )}
                    </div>
                    <div className="app-list__signals">
                        <StorySignals signals={story.signals} />
                    </div>
                    <StoryActions story={story} onRecommend={onRecommend} />
                </article>
            ))}
        </div>
    );
}
