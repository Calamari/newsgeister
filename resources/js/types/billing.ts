/** A price from the configuration: the gross amount in EUR, VAT included. */
export interface Price {
    /** As Mollie writes it: "4.90". */
    amount: string;
    currency: string;
    cents: number;
}

export interface Prices {
    monthly: Price | null;
    yearly: Price | null;
}

export type Interval = 'monthly' | 'yearly';

/** The person's subscription as Settings and the cancel page show it. */
export interface Subscription {
    /** Mollie's status: active, pending (starts later), canceled. */
    status: string;
    /** It still charges. */
    live: boolean;
    interval: Interval;
    /** What each period costs (the price when the subscription was made). */
    amount: Price | null;
    /** The end of the period paid for. */
    paidUntil: string | null;
    nextPaymentDate: string | null;
    /** Nothing more is charged; the paid plan runs until paidUntil. */
    cancelled: boolean;
    /** The cancellation can still be taken back. */
    canKeep: boolean;
    /** A payment failed or was charged back; the plan stays paid until graceEnds. */
    pastDue: boolean;
    graceEnds: string | null;
    /** "Visa ••4242", "SEPA DE…1234"; empty when Mollie hasn't said. */
    paymentMethod: string;
    /** Monthly and yearly can be swapped. */
    canSwitch: boolean;
    /** The payment method can be changed (also while a payment is owed: the checkout takes it). */
    canChangeMethod: boolean;
    /** The bank revoked the payment method: the next payment fails unless it is changed. */
    methodInvalid: boolean;
    /** The period paid for still runs. */
    paidAhead: boolean;
}

/** A receipt we sent for a paid payment. */
export interface Receipt {
    number: string;
    paidAt: string;
    /** "EUR 4.90" */
    amount: string;
    tax: string;
    /** "19 %"; empty under the small business rule. */
    rate: string;
    /** No VAT charged (§ 19 UStG): tax and rate are empty. */
    smallBusiness: boolean;
    country: string;
    periodStart: string;
    periodEnd: string;
    /** The bank took the payment back: the period wasn't paid for after all. */
    chargedBack: boolean;
    /** Some or all of the payment was refunded. */
    refunded: boolean;
}

/** The billing part of Settings. */
export interface BillingView {
    /** Mollie is set up; without it Upgrade says "Coming soon". */
    enabled: boolean;
    prices: Prices;
    /** The small business rule applies (§ 19 UStG): prices don't mention VAT. */
    smallBusiness: boolean;
    subscription: Subscription | null;
    /** A first payment is being processed. */
    pending: boolean;
    /** Mollie's status of the checkout the person was last sent to; "open" until read, "" without one. */
    lastCheckout: string;
    /** The Upgrade buttons show. */
    canUpgrade: boolean;
    receipts: Receipt[];
    /** The subscription ended on Mollie's side (the bank declined its payments) lately. */
    endedByBank: boolean;
}
