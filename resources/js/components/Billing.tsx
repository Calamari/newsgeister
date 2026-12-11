import { Button, SegmentedControl } from '@ds';
import { router } from '@inertiajs/react';
import { useState } from 'react';

import type { Interval, Price, Prices } from '../types/billing';

/** A day as the app writes it: "12 January 2027", in UTC like the server's messages. */
export function formatDay(iso: string | null): string {
    if (!iso) {
        return '';
    }

    return new Date(iso).toLocaleDateString('en-GB', {
        day: 'numeric',
        month: 'long',
        year: 'numeric',
        timeZone: 'UTC',
    });
}

/** An amount from Stripe in its currency, "€4.99"; whole amounts without cents. */
export function formatAmount(price: Price): string {
    const digits =
        new Intl.NumberFormat('en', { style: 'currency', currency: price.currency.toUpperCase() }).resolvedOptions()
            .maximumFractionDigits ?? 2;
    const value = price.amount / 10 ** digits;

    return new Intl.NumberFormat('en-GB', {
        style: 'currency',
        currency: price.currency.toUpperCase(),
        minimumFractionDigits: Number.isInteger(value) ? 0 : digits,
    }).format(value);
}

/** "€4.99 a month, VAT included": the price as Stripe has it. */
export function priceLine(price: Price): string {
    const every =
        price.intervalCount > 1
            ? ` every ${price.intervalCount} ${price.interval}s`
            : price.interval === 'year'
              ? ' a year'
              : ' a month';
    const tax =
        price.taxBehavior === 'inclusive'
            ? ', VAT included'
            : price.taxBehavior === 'exclusive'
              ? ' plus VAT where it applies'
              : '';

    return `${formatAmount(price)}${every}${tax}`;
}

interface UpgradeProps {
    /** Billing is set up; without it the button says "Coming soon". */
    enabled: boolean;
    prices: Prices;
    /** Show the monthly/yearly choice; without it Upgrade starts monthly. */
    choose?: boolean;
    /** The one primary action of the screen. */
    primary?: boolean;
}

/**
 * Upgrade: the price as Stripe has it and a button that starts Stripe
 * Checkout for the signed-in person. Without Stripe, or while no price can be
 * read, it says "Coming soon" and does nothing; it never shows a made-up
 * price.
 */
export function UpgradeChoice({ enabled, prices, choose = true, primary = true }: UpgradeProps) {
    const [interval, setInterval] = useState<Interval>('monthly');
    const [busy, setBusy] = useState(false);
    const price = interval === 'yearly' ? prices.yearly : prices.monthly;

    if (!enabled || !prices.monthly) {
        return (
            <div>
                <Button disabled>Upgrade · Coming soon</Button>
            </div>
        );
    }

    function start() {
        setBusy(true);
        router.post('/billing/checkout', { interval }, { preserveScroll: true, onFinish: () => setBusy(false) });
    }

    return (
        <div className="app-stack app-stack--tight">
            {choose && prices.yearly && (
                <SegmentedControl
                    label="Billed"
                    options={[
                        { value: 'monthly', label: 'Monthly' },
                        { value: 'yearly', label: 'Yearly' },
                    ]}
                    value={interval}
                    onChange={(value) => setInterval(value as Interval)}
                />
            )}
            {price && <p className="body-strong">{priceLine(price)}</p>}
            <div className="app-buttons">
                <Button type="button" variant={primary ? 'primary' : 'secondary'} disabled={busy} onClick={start}>
                    Upgrade
                </Button>
                <span className="meta ng-muted">Payment by Stripe. Cancel any time in Settings.</span>
            </div>
        </div>
    );
}
