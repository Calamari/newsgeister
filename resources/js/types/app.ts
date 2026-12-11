/** The signed-in person as every page sees it: a handle, never an email. */
export interface AuthUser {
    id: number;
    handle: string;
    isAdmin: boolean;
    /** On the paid plan: the sidebar hides its Upgrade link. */
    paid: boolean;
}

export interface SharedProps {
    name: string;
    auth: { user: AuthUser | null };
    /** Recommendations sent to the signed-in person that they haven't seen. */
    friendsUnread: number;
    [key: string]: unknown;
}

export type SocialProvider = 'google' | 'github' | 'microsoft';
