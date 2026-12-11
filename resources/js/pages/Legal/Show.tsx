import { Card } from '@ds';

import { GuestShell } from '../../components/GuestShell';

interface Props {
    page: 'impressum' | 'privacy' | 'terms';
    title: string;
    /** The page rendered on the server from resources/legal/<lang>/<page>.md (no raw HTML passes through). */
    html: string;
}

/** The Impressum, the privacy policy and the terms, in the guest pages' language. */
export default function Show({ title, html }: Props) {
    return (
        <GuestShell title={title} wide>
            <Card>
                {/* The HTML is ours: Markdown from resources/legal rendered by goldmark with raw HTML off. */}
                <article className="app-legal body ng-soft" dangerouslySetInnerHTML={{ __html: html }} />
            </Card>
        </GuestShell>
    );
}
