/** The CSRF token the server keeps in the XSRF-TOKEN cookie, read on every request because it changes at sign-in. */
function xsrfToken(): string {
    const cookie = document.cookie.split('; ').find((c) => c.startsWith('XSRF-TOKEN='));

    return cookie ? decodeURIComponent(cookie.slice('XSRF-TOKEN='.length)) : '';
}

/**
 * Sends a JSON request that answers without a page (204), for the stream's
 * actions and impressions, which must not reload the stream.
 */
export async function send(method: 'POST' | 'PUT' | 'DELETE', url: string, body?: unknown): Promise<void> {
    const response = await fetch(url, {
        method,
        credentials: 'same-origin',
        keepalive: true,
        headers: {
            Accept: 'application/json',
            'Content-Type': 'application/json',
            'X-Requested-With': 'XMLHttpRequest',
            'X-XSRF-TOKEN': xsrfToken(),
        },
        body: body === undefined ? undefined : JSON.stringify(body),
    });
    if (!response.ok) {
        throw new Error(`${method} ${url}: ${response.status}`);
    }
}

/** The answer of a JSON request: the parsed body, and the fields' errors of a 422. */
export interface JSONAnswer<T> {
    ok: boolean;
    status: number;
    data: T | null;
    errors: Record<string, string[]>;
    message: string;
}

/**
 * Sends a JSON request and reads the JSON answer, for dialogs that stay open
 * on a validation error and must not reload the page under them.
 */
export async function request<T>(
    method: 'GET' | 'POST' | 'PUT' | 'DELETE',
    url: string,
    body?: unknown,
): Promise<JSONAnswer<T>> {
    const init: RequestInit = {
        method,
        credentials: 'same-origin',
        headers: {
            Accept: 'application/json',
            'Content-Type': 'application/json',
            'X-Requested-With': 'XMLHttpRequest',
            'X-XSRF-TOKEN': xsrfToken(),
        },
    };
    if (body !== undefined) {
        init.body = JSON.stringify(body);
    }
    const response = await fetch(url, init);
    let json: unknown = null;
    if (response.status !== 204) {
        json = await response.json().catch(() => null);
    }
    const failed = (json ?? {}) as { errors?: Record<string, string[]>; message?: string };

    return {
        ok: response.ok,
        status: response.status,
        data: response.ok ? (json as T) : null,
        errors: response.ok ? {} : (failed.errors ?? {}),
        message: response.ok ? '' : failedMessage(failed),
    };
}

/**
 * The message of a failed request: its first field error, else the server's
 * message on an English page; the framework's own messages ("Not Found",
 * "Server Error") are English, so a German page says it in its own words.
 */
function failedMessage(failed: { errors?: Record<string, string[]>; message?: string }): string {
    const first = Object.values(failed.errors ?? {})[0]?.[0];
    if (first) {
        return first;
    }
    if (typeof document !== 'undefined' && document.documentElement.lang === 'de') {
        return fallbackMessage();
    }

    return failed.message ?? fallbackMessage();
}

/** The message for a failed request without one, in the page's language (<html lang>). */
function fallbackMessage(): string {
    return typeof document !== 'undefined' && document.documentElement.lang === 'de'
        ? 'Etwas ist schiefgegangen. Bitte versuch es noch einmal.'
        : 'Something went wrong. Please try again.';
}
