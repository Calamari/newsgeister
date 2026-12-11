import { Fragment } from 'react';

const link = /\bhttps?:\/\/[^\s<>"']+[^\s<>"'.,;:!?)\]]/g;

/** Splits text into plain parts and http(s) links. */
export function linkParts(text: string): Array<{ text: string; href?: string }> {
    const parts: Array<{ text: string; href?: string }> = [];
    let last = 0;
    for (const match of text.matchAll(link)) {
        const at = match.index ?? 0;
        if (at > last) {
            parts.push({ text: text.slice(last, at) });
        }
        parts.push({ text: match[0], href: match[0] });
        last = at + match[0].length;
    }
    if (last < text.length) {
        parts.push({ text: text.slice(last) });
    }

    return parts;
}

/**
 * Text people wrote (notes and comments), shown as plain text with its line
 * breaks. Web addresses become links marked as user content that search
 * engines don't follow and that can't reach back into this page.
 */
export function LinkedText({ text }: { text: string }) {
    return (
        <span className="app-usertext">
            {linkParts(text).map((part, i) =>
                part.href ? (
                    <a
                        key={i}
                        className="app-link app-underline"
                        href={part.href}
                        rel="ugc nofollow noopener"
                        target="_blank"
                    >
                        {part.text}
                    </a>
                ) : (
                    <Fragment key={i}>{part.text}</Fragment>
                ),
            )}
        </span>
    );
}
