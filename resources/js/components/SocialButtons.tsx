import { Button } from '@ds';

import type { SocialProvider } from '../types/app';

const labels: Record<SocialProvider, string> = {
    google: 'Continue with Google',
    github: 'Continue with GitHub',
    microsoft: 'Continue with Microsoft',
};

/** One button per social login the instance has keys for; nothing without keys. */
export function SocialButtons({ providers }: { providers: SocialProvider[] }) {
    if (providers.length === 0) {
        return null;
    }

    return (
        <div className="app-buttons">
            {providers.map((provider) => (
                <Button key={provider} href={`/auth/${provider}/redirect`}>
                    {labels[provider]}
                </Button>
            ))}
        </div>
    );
}
