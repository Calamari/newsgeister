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

/** A price in its currency, "€4.90"; whole amounts without cents. */
export function formatAmount(price: Price): string {
    const value = price.cents / 100;

    return new Intl.NumberFormat('en-GB', {
        style: 'currency',
        currency: price.currency.toUpperCase(),
        minimumFractionDigits: Number.isInteger(value) ? 0 : 2,
    }).format(value);
}

/**
 * "€4 a month": prices are final, the same in every country. With VAT
 * charged (not under the small business rule) it adds ", VAT included".
 */
export function priceLine(price: Price, interval: Interval, smallBusiness = true): string {
    return `${formatAmount(price)} ${interval === 'yearly' ? 'a year' : 'a month'}${smallBusiness ? '' : ', VAT included'}`;
}

interface UpgradeProps {
    /** Billing is set up; without it the button says "Coming soon". */
    enabled: boolean;
    prices: Prices;
    /** Show the monthly/yearly choice; without it Upgrade starts monthly. */
    choose?: boolean;
    /** The one primary action of the screen. */
    primary?: boolean;
    /** The small business rule applies: the price doesn't mention VAT. */
    smallBusiness?: boolean;
}

/**
 * Upgrade: the configured price and a button that sends the signed-in
 * person to Mollie's checkout for the first payment. Without Mollie set up it
 * says "Coming soon" and does nothing; it never shows a made-up price.
 */
export function UpgradeChoice({ enabled, prices, choose = true, primary = true, smallBusiness = true }: UpgradeProps) {
    const [interval, setChosenInterval] = useState<Interval>('monthly');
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
                    onChange={(value) => setChosenInterval(value as Interval)}
                />
            )}
            {price && <p className="body-strong">{priceLine(price, interval, smallBusiness)}</p>}
            <div className="app-buttons">
                <Button type="button" variant={primary ? 'primary' : 'secondary'} disabled={busy} onClick={start}>
                    Upgrade
                </Button>
                <span className="meta ng-muted">
                    Payment by Mollie: card, PayPal, iDEAL and more (later payments may go by SEPA Direct Debit). Cancel
                    any time in Settings.
                </span>
            </div>
        </div>
    );
}
