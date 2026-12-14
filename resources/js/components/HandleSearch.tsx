import { Button, TextField } from '@ds';
import { router } from '@inertiajs/react';
import { useEffect, useState } from 'react';

import { request } from '../lib/http';
import { useTexts } from '../lib/i18n';
import type { SearchResult } from '../types/social';
import { HandleAvatar } from './HandleAvatar';
import { TextLink } from './TextLink';

const texts = {
    en: {
        find: 'Find a handle',
        nobody: 'Nobody has a handle that starts like that.',
        count: (n: number) => (n === 1 ? '1 public recommendation' : `${n} public recommendations`),
        add: 'Add friend',
        accept: 'Accept',
        requested: 'Requested',
        friends: 'Friends',
    },
    de: {
        find: 'Handle suchen',
        nobody: 'Niemand hat einen Handle, der so anfängt.',
        count: (n: number) => (n === 1 ? '1 öffentliche Empfehlung' : `${n} öffentliche Empfehlungen`),
        add: 'Als Freund hinzufügen',
        accept: 'Annehmen',
        requested: 'Angefragt',
        friends: 'Befreundet',
    },
};

/**
 * Finds people by the start of their handle (two letters at least) and
 * sends friend requests. Results show the handle and the count of public
 * recommendations, nothing else.
 */
export function HandleSearch() {
    const t = useTexts(texts);
    const [query, setQuery] = useState('');
    const [results, setResults] = useState<SearchResult[]>([]);
    const [searched, setSearched] = useState(false);

    useEffect(() => {
        const q = query.trim().replace(/^@/, '');
        if (q.length < 2) {
            setResults([]);
            setSearched(false);
            return;
        }
        const timer = window.setTimeout(async () => {
            const answer = await request<{ results: SearchResult[] }>(
                'GET',
                `/friends/search?q=${encodeURIComponent(q)}`,
            );
            setResults(answer.data?.results ?? []);
            setSearched(true);
        }, 250);

        return () => window.clearTimeout(timer);
    }, [query]);

    const ask = (handle: string) =>
        router.post('/friend-requests', { handle }, { preserveScroll: true, onSuccess: () => setQuery('') });
    const accept = (handle: string) =>
        router.put(
            `/friend-requests/${handle}`,
            { accept: true },
            { preserveScroll: true, onSuccess: () => setQuery('') },
        );

    return (
        <div className="app-stack app-stack--tight">
            <TextField
                label={t.find}
                hideLabel
                type="search"
                placeholder={t.find}
                autoComplete="off"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
            />
            {searched && results.length === 0 && <p className="meta ng-muted">{t.nobody}</p>}
            {results.length > 0 && (
                <ul className="app-picks">
                    {results.map((r) => (
                        <li key={r.handle} className="app-pick">
                            <HandleAvatar handle={r.handle} size="sm" />
                            <div className="app-lines">
                                <TextLink href={`/@${r.handle}/recommends`}>@{r.handle}</TextLink>
                                <span className="meta ng-muted">{t.count(r.publicRecommendations)}</span>
                            </div>
                            {r.state === '' && (
                                <Button size="sm" icon="plus" onClick={() => ask(r.handle)}>
                                    {t.add}
                                </Button>
                            )}
                            {r.state === 'asked' && (
                                <Button size="sm" onClick={() => accept(r.handle)}>
                                    {t.accept}
                                </Button>
                            )}
                            {r.state === 'requested' && <span className="meta ng-muted">{t.requested}</span>}
                            {r.state === 'friends' && <span className="meta ng-muted">{t.friends}</span>}
                        </li>
                    ))}
                </ul>
            )}
        </div>
    );
}
