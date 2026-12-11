/** A Stripe Price as the app shows it; the amount is in the currency's smallest unit. */
export interface Price {
    id: string;
    amount: number;
    currency: string;
    interval: 'month' | 'year';
    intervalCount: number;
    /** inclusive: the amount includes VAT; exclusive: VAT is added at checkout. */
    taxBehavior: 'inclusive' | 'exclusive' | 'unspecified' | '';
}

export interface Prices {
    monthly: Price | null;
    yearly: Price | null;
}

/** A subscription that hasn't ended, as Settings and the cancel page show it. */
export interface Subscription {
    status: string;
    interval: string;
    periodEnd: string | null;
    /** Set to end at endsAt; paid until then. */
    cancelling: boolean;
    endsAt: string | null;
    pastDue: boolean;
    unpaid: boolean;
    incomplete: boolean;
}

/** The billing part of Settings. */
export interface BillingView {
    /** Stripe is set up; without it Upgrade says "Coming soon". */
    enabled: boolean;
    prices: Prices;
    subscription: Subscription | null;
    /** There is a Stripe customer, so "Manage billing" opens the portal. */
    canManage: boolean;
}

export type Interval = 'monthly' | 'yearly';
