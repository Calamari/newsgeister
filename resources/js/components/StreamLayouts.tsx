import { CoverArt } from '@ds';
import type { CoverPalette } from '@ds';

import type { StreamStory } from '../types/stream';
import { StoryActions, StoryMeta, StreamTile } from './StreamTile';
import { StorySignals } from './StorySignals';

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

const palettes: CoverPalette[] = ['dawn', 'mint', 'lilac', 'harbour', 'ember', 'mist'];

/**
 * Compact list (paid): one row per story with a small cover, the title, the
 * signals and the actions, in the stream tiles' card; on narrow screens the
 * signals and actions go below the title.
 */
export function StreamList({ stories, showWhyEverywhere, tileRef, onRecommend }: Props) {
    return (
        <div className="app-list">
            {stories.map((story) => (
                <article key={story.id} ref={tileRef} data-story={story.id} className="app-list__row">
                    <div className="app-list__cover">
                        <CoverArt
                            image={story.image || undefined}
                            palette={palettes[story.id % palettes.length]}
                            sunX={15 + ((story.id * 37) % 70)}
                            side
                        />
                    </div>
                    <div className="app-list__body">
                        <StoryMeta story={story} />
                        <h2 className="ng-tile__title tile-title-sm">
                            <a href={`/items/${story.id}/open`}>{story.title}</a>
                        </h2>
                        {showWhyEverywhere && story.why !== '' && (
                            <p className="meta ng-soft">
                                <span className="ng-why">Why? </span>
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
