import { Button, SegmentedControl } from '@ds';
import { router } from '@inertiajs/react';
import { useState } from 'react';

import { localeTag } from '../lib/format';
import { useLocale, useTexts } from '../lib/i18n';
import type { Interval, Price, Prices } from '../types/billing';

const texts = {
    en: {
        year: 'a year',
        month: 'a month',
        vat: ', VAT included',
        comingSoon: 'Upgrade · Coming soon',
        billed: 'Billed',
        monthly: 'Monthly',
        yearly: 'Yearly',
        upgrade: 'Upgrade',
        mollie: 'Payment by Mollie: card, PayPal, iDEAL and more (later payments may go by SEPA Direct Debit). Cancel any time in Settings.',
    },
    de: {
        year: 'im Jahr',
        month: 'im Monat',
        vat: ', inkl. MwSt.',
        comingSoon: 'Upgrade · Bald verfügbar',
        billed: 'Abrechnung',
        monthly: 'Monatlich',
        yearly: 'Jährlich',
        upgrade: 'Upgrade',
        mollie: 'Zahlung über Mollie: Karte, PayPal, iDEAL und mehr (spätere Zahlungen ggf. per SEPA-Lastschrift). Jederzeit in den Einstellungen kündbar.',
    },
};

/**
 * Billing dates and prices in the page's language: a day as the app writes
 * it ("12 January 2027", in UTC like the server's messages), a price in its
 * currency ("€4.90"; whole amounts without cents) and a price line ("€4 a
 * month": prices are final, the same in every country; with VAT charged,
 * not under the small business rule, it adds ", VAT included").
 */
export function useBillingFormat() {
    const locale = useLocale();
    const t = texts[locale];
    const tag = localeTag[locale];

    const formatAmount = (price: Price): string => {
        const value = price.cents / 100;

        return new Intl.NumberFormat(tag, {
            style: 'currency',
            currency: price.currency.toUpperCase(),
            minimumFractionDigits: Number.isInteger(value) ? 0 : 2,
        }).format(value);
    };

    return {
        formatDay: (iso: string | null): string => {
            if (!iso) {
                return '';
            }

            return new Date(iso).toLocaleDateString(tag, {
                day: 'numeric',
                month: 'long',
                year: 'numeric',
                timeZone: 'UTC',
            });
        },
        formatAmount,
        priceLine: (price: Price, interval: Interval, smallBusiness = true): string => {
            return `${formatAmount(price)} ${interval === 'yearly' ? t.year : t.month}${smallBusiness ? '' : t.vat}`;
        },
    };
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
    const t = useTexts(texts);
    const { priceLine } = useBillingFormat();
    const [interval, setChosenInterval] = useState<Interval>('monthly');
    const [busy, setBusy] = useState(false);
    const price = interval === 'yearly' ? prices.yearly : prices.monthly;

    if (!enabled || !prices.monthly) {
        return (
            <div>
                <Button disabled>{t.comingSoon}</Button>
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
                    label={t.billed}
                    options={[
                        { value: 'monthly', label: t.monthly },
                        { value: 'yearly', label: t.yearly },
                    ]}
                    value={interval}
                    onChange={(value) => setChosenInterval(value as Interval)}
                />
            )}
            {price && <p className="body-strong">{priceLine(price, interval, smallBusiness)}</p>}
            <div className="app-buttons">
                <Button type="button" variant={primary ? 'primary' : 'secondary'} disabled={busy} onClick={start}>
                    {t.upgrade}
                </Button>
                <span className="meta ng-muted">{t.mollie}</span>
            </div>
        </div>
    );
}
