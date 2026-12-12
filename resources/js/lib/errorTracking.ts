import type { ErrorEvent } from '@sentry/browser';

import type { ErrorTracking } from '../types/app';

// Shapes of what must not leave the browser, as internal/redact on the
// server: addresses, query strings, keys and tokens.
const address = /[\p{L}\p{N}._%+\-'!#$&*^`{|}~]+(?:@|%40)[\p{L}\p{N}.\-[\]:]+/gu;
const query = /(\b[a-z][a-z0-9+.-]*:\/\/[^\s"'<>?#]*)\?[^\s"'<>#]*/gi;
const secret =
    /\b(?:whsec_[A-Za-z0-9+/=]+|re_[A-Za-z0-9_]{16,}|sk-[A-Za-z0-9_-]{20,}|pa-[A-Za-z0-9_-]{20,}|eu_(?:live|test)_[A-Za-z0-9_-]+|(?:live|test|access)_[A-Za-z0-9]{20,})/g;
const bearer = /\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]+/gi;

/** redact takes addresses, query strings, keys and tokens out of a text. */
export function redact(text: string): string {
    return text
        .replace(query, '$1?…')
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

/** scrub takes out of an event what must not leave the browser. */
export function scrub(event: ErrorEvent): ErrorEvent {
    delete event.user;
    delete event.breadcrumbs;
    delete event.extra;
    if (event.request) {
        event.request = { url: event.request.url ? pathOnly(event.request.url) : undefined };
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
