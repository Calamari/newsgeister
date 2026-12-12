/** The signed-in person as every page sees it: a handle, never an email. */
export interface AuthUser {
    id: number;
    handle: string;
    isAdmin: boolean;
    /** On the paid plan. */
    paid: boolean;
    /** The sidebar shows its Upgrade link: free, no live subscription, no Checkout being processed. */
    canUpgrade: boolean;
}

export interface SharedProps {
    name: string;
    auth: { user: AuthUser | null };
    /** Recommendations sent to the signed-in person that they haven't seen. */
    friendsUnread: number;
    /** The guest pages' language. */
    locale: 'en' | 'de';
    /** Set when the signed-in person hasn't accepted the current terms. */
    termsUpdate: TermsUpdate | null;
    /** Set when browser errors go to a Sentry-compatible service (SENTRY_BROWSER_DSN). */
    errorTracking: ErrorTracking | null;
    [key: string]: unknown;
}

/** A version of the terms the signed-in person hasn't accepted yet. */
export interface TermsUpdate {
    version: string;
    /** What changed, in the page's language. */
    changes: string;
    /** Accepting it is required before going on (a change to the paid terms). */
    blocking: boolean;
}

export type SocialProvider = 'google' | 'github' | 'microsoft';

export interface ErrorTracking {
    dsn: string;
    environment: string;
    release: string;
}
