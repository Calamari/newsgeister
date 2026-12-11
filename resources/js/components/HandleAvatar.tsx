import { Avatar } from '@ds';
import type { AvatarTone } from '@ds';

const tones: AvatarTone[] = ['accent', 'violet', 'sun', 'ink'];

/** The tone a handle always gets, so a person keeps their colour. */
export function handleTone(handle: string): AvatarTone {
    let sum = 0;
    for (const ch of handle) {
        sum = (sum * 31 + ch.charCodeAt(0)) % 9973;
    }

    return tones[sum % tones.length];
}

/** The design system's Avatar for a handle: its first letter, in the handle's tone. */
export function HandleAvatar({ handle, size }: { handle: string; size?: 'md' | 'sm' }) {
    return <Avatar initial={handle.charAt(0).toUpperCase()} tone={handleTone(handle)} size={size} />;
}
