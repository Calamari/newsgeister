import { Button } from '@ds';

import { useTexts } from '../lib/i18n';
import type { SocialProvider } from '../types/app';

const names: Record<SocialProvider, string> = { google: 'Google', github: 'GitHub', microsoft: 'Microsoft' };

const texts = {
    en: { continueWith: (name: string) => `Continue with ${name}` },
    de: { continueWith: (name: string) => `Weiter mit ${name}` },
};

/** One button per social login the instance has keys for; nothing without keys. */
export function SocialButtons({ providers }: { providers: SocialProvider[] }) {
    const t = useTexts(texts);
    if (providers.length === 0) {
        return null;
    }

    return (
        <div className="app-buttons">
            {providers.map((provider) => (
                <Button key={provider} href={`/auth/${provider}/redirect`}>
                    {t.continueWith(names[provider])}
                </Button>
            ))}
        </div>
    );
}
