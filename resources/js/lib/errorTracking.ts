import type { ErrorEvent } from '@sentry/browser';

import type { ErrorTracking } from '../types/app';

// Shapes of what must not leave the browser, as internal/redact on the
// server: addresses, query strings, keys and tokens, and the tokens in
// the paths of the app's own links.
const address = /[\p{L}\p{N}._%+\-'!#$&*^`{|}~]+(?:@|%40)[\p{L}\p{N}.\-[\]:]+/gu;
const query = /(\b[a-z][a-z0-9+.-]*:\/\/[^\s"'<>?#]*)\?[^\s"'<>#]*/gi;
const secret =
    /\b(?:AGE-SECRET-KEY-(?:PQ-)?1[A-Z0-9]+|whsec_[A-Za-z0-9+/=]+|re_[A-Za-z0-9_]{16,}|sk-[A-Za-z0-9_-]{20,}|pa-[A-Za-z0-9_-]{20,}|eu_(?:live|test)_[A-Za-z0-9_-]+|(?:live|test|access)_[A-Za-z0-9]{20,})/g;
const bearer = /\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]+/gi;

/** The app's routes with a secret in the path, as internal/redact.TokenRoutes. */
const tokenRoutes = [
    '/reset-password/{token}',
    '/invites/{token}',
    '/opt-out/{code}',
    '/d/{token}',
    '/digest/unsubscribe/{code}',
    '/settings/email/{user}/{hash}',
    '/email/verify/{id}/{hash}',
].map((pattern) => {
    const path = pattern
        .split('/')
        .slice(1)
        .map((part) => (part.startsWith('{') ? '[^/\\s"\'<>?#]+' : part.replace(/[.*+?^${}()|[\]\\-]/g, '\\$&')))
        .join('/');
    return {
        re: new RegExp(`(^|[\\s"'(\\[<=,]|://[^/\\s"'<>]+)/${path}([/?#\\s"'<>)\\],]|$)`, 'g'),
        pattern,
    };
});

function tokenPaths(text: string): string {
    return tokenRoutes.reduce((t, r) => t.replace(r.re, `$1${r.pattern}$2`), text);
}

/** routePath is a path as its route's pattern: token routes, and {id} for a segment that names a record. */
function routePath(path: string): string {
    return tokenPaths(path)
        .split('/')
        .map((part) => {
            if (part === '' || part.startsWith('{')) return part;
            if (part.startsWith('@')) return '{handle}';
            if (/^[0-9]+$/.test(part) || (part.length >= 16 && /^[A-Za-z0-9_-]*[0-9][A-Za-z0-9_-]*$/.test(part))) {
                return '{id}';
            }
            return part;
        })
        .join('/');
}

/** redact takes addresses, query strings, keys and tokens out of a text. */
export function redact(text: string): string {
    return tokenPaths(text.replace(query, '$1?…'))
        .replace(bearer, '$1 [secret]')
        .replace(secret, '[secret]')
        .replace(address, '[address]');
}

/** pathOnly keeps a URL's origin and path, without query or fragment. */
function pathOnly(url: string): string {
    try {
        const u = new URL(url);
        return redact(u.origin + u.pathname);
    } catch {
        return '';
    }
}

/** routeOnly keeps a page URL's origin and its route pattern. */
function routeOnly(url: string): string {
    try {
        const u = new URL(url);
        return redact(u.origin + routePath(u.pathname));
    } catch {
        return '';
    }
}

/** scrub takes out of an event what must not leave the browser. */
export function scrub(event: ErrorEvent): ErrorEvent {
    delete event.user;
    delete event.breadcrumbs;
    delete event.extra;
    if (event.request) {
        event.request = { url: event.request.url ? routeOnly(event.request.url) : undefined };
    }
    if (event.message) {
        event.message = redact(event.message);
    }
    for (const exception of event.exception?.values ?? []) {
        if (exception.value) {
            exception.value = redact(exception.value);
        }
        for (const frame of exception.stacktrace?.frames ?? []) {
            if (frame.filename) {
                frame.filename = pathOnly(frame.filename) || frame.filename;
            }
            if (frame.abs_path) {
                frame.abs_path = pathOnly(frame.abs_path) || frame.abs_path;
            }
        }
    }
    if (event.transaction) {
        event.transaction = redact(event.transaction);
    }
    for (const [key, value] of Object.entries(event.tags ?? {})) {
        if (typeof value === 'string') {
            event.tags![key] = redact(value);
        }
    }

    return event;
}

/**
 * startErrorTracking loads the Sentry SDK, only when the server set a DSN:
 * without one nothing is loaded and nothing is sent.
 */
export async function startErrorTracking(settings: ErrorTracking | null | undefined): Promise<void> {
    if (!settings?.dsn) {
        return;
    }
    const Sentry = await import('@sentry/browser');
    Sentry.init({
        dsn: settings.dsn,
        environment: settings.environment,
        release: settings.release || undefined,
        // No user, cookies, headers, bodies or query strings.
        dataCollection: { userInfo: false, cookies: false, httpHeaders: false, httpBodies: [], urlQueryParams: false },
        // Errors only: no performance traces, no replays, no breadcrumbs of
        // clicks, requests or console lines.
        tracesSampleRate: 0,
        maxBreadcrumbs: 0,
        beforeBreadcrumb: () => null,
        beforeSend: (event) => scrub(event),
    });
}
