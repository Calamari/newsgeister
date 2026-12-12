import type { CoverPalette } from '@ds';
import { useEffect, useRef, useState } from 'react';

const palettes: CoverPalette[] = ['dawn', 'mint', 'lilac', 'harbour', 'ember', 'mist'];

/** How wide a tile's cover shows, for the browser to pick a picture size. */
export const COVER_SIZES = {
    feature: '(max-width: 720px) 100vw, 66vw',
    tall: '(max-width: 720px) 100vw, 33vw',
    small: '(max-width: 720px) 100vw, 33vw',
    side: '(max-width: 720px) 100vw, 25vw',
    list: '5rem',
} as const;

interface Props {
    /** The story's id picks the generated cover's colours and sun. */
    storyId: number;
    /** Our copy of the article's picture (/img/…); empty for the generated cover. */
    image?: string;
    /** "/img/…-480.webp 480w, /img/…-960.webp 960w". */
    srcSet?: string;
    sizes?: string;
    height?: string;
    side?: boolean;
}

/**
 * The design system's CoverArt with our copy of the article's picture in
 * the sizes we keep (srcset). The picture is decoration: the title next to
 * it says what the story is, so it has an empty alt and the cover is hidden
 * from screen readers. If the picture doesn't load, the generated cover
 * (sky, sun, hills) shows instead.
 */
export function StoryCover({ storyId, image, srcSet, sizes, height = '140px', side }: Props) {
    const [failed, setFailed] = useState(false);
    const img = useRef<HTMLImageElement>(null);
    // A new picture gets a fresh try; one that failed before React saw it counts as failed.
    useEffect(() => {
        const el = img.current;
        setFailed(!!(el && el.complete && el.naturalWidth === 0));
    }, [image]);
    const palette = palettes[storyId % palettes.length];
    const showImage = !!image && !failed;

    return (
        <div
            aria-hidden="true"
            className={`ng-cover ng-cover--${palette}${side ? ' ng-cover--side' : ''}`}
            style={side ? undefined : { height }}
        >
            {showImage ? (
                <img
                    ref={img}
                    className="ng-cover__img"
                    src={image}
                    srcSet={srcSet || undefined}
                    sizes={srcSet ? sizes : undefined}
                    alt=""
                    loading="lazy"
                    decoding="async"
                    onError={() => setFailed(true)}
                />
            ) : (
                <>
                    <div className="ng-cover__sun" style={{ left: `${15 + ((storyId * 37) % 70)}%` }} />
                    <div className="ng-cover__near" />
                    <div className="ng-cover__far" />
                </>
            )}
        </div>
    );
}
