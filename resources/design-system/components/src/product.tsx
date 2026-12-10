import * as React from 'react';
import type * as T from './types';
import { cx, Icon, Logo, Button, IconButton, Chip, Avatar } from './core';

const SIGNALS: Array<{ key: 'facts' | 'hype' | 'ai'; label: string }> = [
  { key: 'facts', label: 'Facts' }, { key: 'hype', label: 'Hype' }, { key: 'ai', label: 'AI' },
];
const clamp = (n: number) => Math.max(0, Math.min(100, n));
const pct = (a: number, b: number) => Math.round((a / b) * 100) + '%';

export function SignalBars(props: T.SignalBarsProps) {
  return (
    <div className="ng-signals caption">
      {SIGNALS.map((s) => (
        <div key={s.key} className="ng-signals__item">
          {s.label} {props[s.key]}
          <div className="ng-signals__track"><div className={'ng-signals__fill ng-signal--' + s.key} style={{ width: clamp(props[s.key]) + '%' }} /></div>
        </div>
      ))}
    </div>
  );
}

/** The picture of a story: its og:image when there is one, the generated sky-and-hills picture otherwise. */
export function CoverArt({ image, alt = '', palette = 'dawn', sunX = 60, height = '140px', side }: T.CoverArtProps) {
  const [failed, setFailed] = React.useState(false);
  const img = React.useRef<HTMLImageElement>(null);
  // A new URL gets a fresh try; an image that had already failed before this ran counts as failed.
  React.useEffect(() => {
    const el = img.current;
    setFailed(!!(el && el.complete && el.naturalWidth === 0));
  }, [image]);
  const showImage = !!image && !failed;
  return (
    <div aria-hidden={showImage && alt ? undefined : 'true'} className={cx('ng-cover', 'ng-cover--' + palette, side && 'ng-cover--side')} style={side ? undefined : { height }}>
      {showImage ? (
        <img ref={img} className="ng-cover__img" src={image} alt={alt} loading="lazy" referrerPolicy="no-referrer" onError={() => setFailed(true)} />
      ) : (
        <>
          <div className="ng-cover__sun" style={{ left: clamp(sunX) + '%' }} />
          <div className="ng-cover__near" />
          <div className="ng-cover__far" />
        </>
      )}
    </div>
  );
}

const TILE: Record<T.TileVariant, { cover: 'top' | 'side' | 'none'; h: string; title: string; what: boolean; tags: boolean; why: boolean }> = {
  feature: { cover: 'top', h: '230px', title: 'tile-title-xl', what: true, tags: true, why: true },
  tall: { cover: 'top', h: '170px', title: 'tile-title-lg', what: true, tags: true, why: true },
  side: { cover: 'side', h: '0', title: 'tile-title-lg', what: true, tags: false, why: false },
  small: { cover: 'top', h: '72px', title: 'tile-title-sm', what: false, tags: false, why: false },
  text: { cover: 'none', h: '0', title: 'tile-title-md', what: false, tags: false, why: true },
};

export function StoryTile({ story, variant = 'tall', liked, disliked, saved, onLike, onDislike, onSave, agentHref, style }: T.StoryTileProps) {
  const v = TILE[variant];
  const cover = v.cover === 'none' ? null : <CoverArt image={story.image} palette={story.palette} sunX={story.sunX} height={v.h} side={v.cover === 'side'} />;
  return (
    <article className={cx('ng-tile', 'ng-tile--' + variant)} style={style}>
      {cover}
      <div className="ng-tile__main">
        <div className="ng-tile__body">
          <div className="meta ng-muted"><span className="ng-tile__source">{story.source}</span> · {story.time} · {story.readTime}</div>
          <h2 className={cx('ng-tile__title', v.title)}><a href={story.href || '#'}>{story.title}</a></h2>
          {v.what && <p className="body ng-soft">{story.what}</p>}
          {v.tags && story.tags && story.tags.length > 0 && (
            <div className="ng-tile__tags">{story.tags.map((t, i) => <Chip key={t} tone={i === 0 ? 'accent' : 'neutral'}>{t}</Chip>)}</div>
          )}
          <div className="ng-tile__signals"><SignalBars facts={story.facts} hype={story.hype} ai={story.ai} /></div>
          {v.why && <p className="ng-tile__why meta"><span className="ng-why">Why? </span>{story.why}</p>}
        </div>
        <div className="ng-tile__actions">
          <IconButton icon="save" label="Save for later" pressed={!!saved} onClick={onSave} />
          <IconButton icon="like" label="Like: more like this" pressed={!!liked} onClick={onLike} />
          <IconButton icon="dislike" label="Dislike: less like this" pressed={!!disliked} onClick={onDislike} />
          {agentHref && <IconButton icon="agent" label="Tell the agent what is wrong with this story" href={agentHref} />}
        </div>
      </div>
    </article>
  );
}

type Slot = [T.TileVariant, string, string];
/** Three arrangements on a 6-column grid: [variant, grid-column, grid-row] per rank. */
export const MOSAIC_LAYOUTS: Slot[][] = [
  [['feature', '1 / span 4', '1 / span 2'], ['tall', '5 / span 2', '3 / span 2'], ['side', '1 / span 4', '3'], ['text', '5 / span 2', '1'], ['small', '5 / span 2', '2'], ['text', '1 / span 2', '4'], ['small', '3 / span 2', '4']],
  [['feature', '3 / span 4', '1 / span 2'], ['tall', '1 / span 2', '1 / span 2'], ['side', '1 / span 4', '3'], ['small', '5 / span 2', '3'], ['text', '1 / span 2', '4'], ['small', '3 / span 2', '4'], ['text', '5 / span 2', '4']],
  [['feature', '1 / span 3', '1 / span 2'], ['side', '4 / span 3', '1'], ['side', '4 / span 3', '2'], ['tall', '1 / span 2', '3 / span 2'], ['tall', '3 / span 2', '3 / span 2'], ['text', '5 / span 2', '3'], ['small', '5 / span 2', '4']],
];

export function Mosaic({ stories, layout = 0, tileProps }: T.MosaicProps) {
  const slots = MOSAIC_LAYOUTS[layout] || MOSAIC_LAYOUTS[0];
  return (
    <div className="ng-mosaic">
      {stories.slice(0, slots.length).map((story, i) => (
        <StoryTile key={story.id} story={story} variant={slots[i][0]} style={{ gridColumn: slots[i][1], gridRow: slots[i][2] }} {...(tileProps ? tileProps(story) : {})} />
      ))}
    </div>
  );
}

export function StatTile({ label, value, note }: T.StatTileProps) {
  return (
    <div className="ng-card ng-stat">
      <div className="meta ng-muted">{label}</div>
      <div className="kpi">{value}</div>
      {note && <div className="meta ng-muted">{note}</div>}
    </div>
  );
}

export function FunnelChart({ steps }: T.FunnelChartProps) {
  const whole = steps.length ? steps[0].value : 1;
  return (
    <div className="ng-funnel">
      {steps.map((s) => (
        <div key={s.label} className="ng-funnel__row table" title={s.label + ': ' + s.value + ', ' + pct(s.value, whole) + ' of ' + steps[0].label.toLowerCase()}>
          <span className="ng-funnel__label">{s.label}</span>
          <div className="ng-funnel__plot"><div className="ng-funnel__bar" style={{ width: (s.value / whole) * 100 + '%' }} /></div>
          <span className="ng-funnel__value">{s.value} <span className="ng-muted">{pct(s.value, whole)}</span></span>
        </div>
      ))}
    </div>
  );
}

export function DailyBars({ days, totalLabel = 'Arrived', partLabel = 'Read' }: T.DailyBarsProps) {
  const [hover, setHover] = React.useState(-1);
  const max = Math.max(1, ...days.map((d) => d.total));
  const sum = (k: 'total' | 'part') => days.reduce((s, d) => s + d[k], 0);
  const line = (d: T.DayDatum) => d.label + ': ' + d.total + ' ' + totalLabel.toLowerCase() + ', ' + d.part + ' ' + partLabel.toLowerCase();
  return (
    <div className="ng-daily">
      <p className="meta ng-muted" aria-live="polite">
        {hover >= 0 ? line(days[hover]) : sum('total') + ' ' + totalLabel.toLowerCase() + ' and ' + sum('part') + ' ' + partLabel.toLowerCase() + ' in ' + days.length + ' days. Point at a day for its numbers.'}
      </p>
      <div className="ng-legend caption">
        <span><i className="ng-legend__key ng-legend__key--context" />{totalLabel}</span>
        <span><i className="ng-legend__key ng-legend__key--part" />{partLabel}</span>
      </div>
      <div className="ng-daily__plot">
        {days.map((d, i) => (
          <button key={d.label} type="button" className="ng-daily__col caption" aria-label={line(d)} onMouseEnter={() => setHover(i)} onFocus={() => setHover(i)} onMouseLeave={() => setHover(-1)} onBlur={() => setHover(-1)}>
            <span>{d.total}</span>
            <div className="ng-daily__total" style={{ height: Math.round((d.total / max) * 140) + 'px' }}>
              <div className="ng-daily__part" style={{ height: (d.part / d.total) * 100 + '%' }} />
            </div>
          </button>
        ))}
      </div>
      <div className="ng-daily__axis caption">
        {days.map((d) => <span key={d.label}>{d.label}<br /><b>{d.part} {partLabel.toLowerCase()}</b></span>)}
      </div>
    </div>
  );
}

/** What the limit does, per signal: Facts hides what is below it, Hype and AI what is above. */
const LIMIT: Record<'facts' | 'hype' | 'ai', { lower: boolean; verb: string }> = {
  facts: { lower: true, verb: 'hide stories below' },
  hype: { lower: false, verb: 'turn down stories above' },
  ai: { lower: false, verb: 'hide stories above' },
};
const HANDLE = 20; // px, the handle's width (space-20); a range input's thumb centre runs from half of it to 100% minus half
const handleX = (p: number) => 'calc(' + p + '% + ' + (HANDLE / 2 - (p * HANDLE) / 100) + 'px)';

export function SignalCompare({ rows, valueLabel = 'you read', referenceLabel = 'all arrivals', preferenceLabel = 'your limit', onPreferenceChange }: T.SignalCompareProps) {
  return (
    <div className="ng-compare">
      {rows.map((r) => {
        const name = SIGNALS.filter((s) => s.key === r.signal)[0].label;
        const has = typeof r.preference === 'number';
        const pref = has ? clamp(r.preference as number) : 0;
        const limit = LIMIT[r.signal];
        return (
          <div key={r.signal} className={cx('ng-compare__row', has && 'ng-compare__row--pref')} title={name + ': ' + valueLabel + ' ' + r.value + ', ' + referenceLabel + ' ' + r.reference + (has ? ', ' + preferenceLabel + ' ' + pref : '')}>
            <div className="ng-compare__head table"><span className="body-strong">{name}</span><span className="ng-soft">{valueLabel} {r.value} · {referenceLabel} {r.reference}{has && <> · {preferenceLabel} {pref}</>}</span></div>
            <div className="ng-compare__track">
              {has && <div className="ng-compare__zone" style={limit.lower ? { left: 0, width: handleX(pref) } : { left: handleX(pref), right: 0 }} />}
              <div className={'ng-compare__fill ng-signal--' + r.signal} style={{ width: clamp(r.value) + '%' }} />
              <div className="ng-compare__tick" style={{ left: clamp(r.reference) + '%' }} />
              {has && (
                <input className="ng-compare__range" type="range" min={1} max={100} value={pref} disabled={!onPreferenceChange}
                  aria-label={name + ': ' + limit.verb} aria-valuetext={limit.verb + ' ' + pref}
                  onChange={(e) => onPreferenceChange && onPreferenceChange(r.signal, Number(e.target.value))} />
              )}
            </div>
          </div>
        );
      })}
    </div>
  );
}

export function DataTable({ columns, rows, footer, rowHeader, minWidth = 560 }: T.DataTableProps) {
  const head = rowHeader || (columns[0] && columns[0].key);
  const cell = (c: T.TableColumn, row: Record<string, React.ReactNode>, foot?: boolean) => {
    const cls = cx('table', c.align === 'right' && 'ng-table__num', foot && 'ng-table__foot');
    return c.key === head ? <th key={c.key} scope="row" className={cls}>{row[c.key]}</th> : <td key={c.key} className={cls}>{row[c.key]}</td>;
  };
  return (
    <div className="ng-table__scroll">
      <table className="ng-table" style={{ minWidth }}>
        <thead><tr>{columns.map((c) => <th key={c.key} scope="col" className={cx('caption', c.align === 'right' && 'ng-table__num')} style={c.width ? { width: c.width + '%' } : undefined}>{c.label}</th>)}</tr></thead>
        <tbody>{rows.map((row, i) => <tr key={i}>{columns.map((c) => cell(c, row))}</tr>)}</tbody>
        {footer && <tfoot><tr>{columns.map((c) => cell(c, footer, true))}</tr></tfoot>}
      </table>
    </div>
  );
}

export function ChatBubble({ from, children }: T.ChatBubbleProps) {
  return <div className={cx('ng-bubble', 'body', 'ng-bubble--' + from)}>{children}</div>;
}

export function ProposalOption({ title, description, effect, applied, onApply }: T.ProposalOptionProps) {
  return (
    <div className={cx('ng-proposal', applied && 'ng-proposal--on')}>
      <div className="ng-proposal__text">
        <div className="body-strong">{title}</div>
        <div className="table ng-soft">{description}</div>
        {effect && <div className="meta ng-muted">{effect}</div>}
      </div>
      <Button aria-pressed={!!applied} onClick={onApply}>{applied ? 'Applied' : 'Apply'}</Button>
    </div>
  );
}

export function Composer({ label, value, onChange, onSubmit, placeholder, quickReplies }: T.ComposerProps) {
  const send = (text: string) => { const t = text.trim(); if (t && onSubmit) onSubmit(t); };
  return (
    <div className="ng-composer">
      {quickReplies && quickReplies.length > 0 && (
        <>
          <div className="meta ng-muted">Quick answers</div>
          <div className="ng-composer__chips">{quickReplies.map((q) => <Button key={q} size="sm" pill onClick={() => send(q)}>{q}</Button>)}</div>
        </>
      )}
      <form className="ng-composer__form" onSubmit={(e) => { e.preventDefault(); send(value); }}>
        <input className="ng-input body" aria-label={label} value={value} placeholder={placeholder} onChange={(e) => onChange && onChange(e.target.value)} />
        <button type="submit" className="ng-btn button ng-btn--primary ng-btn--square" aria-label="Send"><Icon name="send" /></button>
      </form>
    </div>
  );
}

export function Comment({ who, initial, tone, children }: T.CommentProps) {
  return <div className="ng-comment table"><Avatar initial={initial} tone={tone} size="sm" /><span><span className="body-strong ng-comment__who">{who}</span> · {children}</span></div>;
}

export function FriendCard({ handle, initial, tone, overlap, top, href = '#' }: T.FriendCardProps) {
  return (
    <div className="ng-card ng-friend">
      <div className="ng-friend__head"><Avatar initial={initial} tone={tone} /><div><div className="ng-friend__handle tile-title-sm">{handle}</div><div className="meta ng-muted">{overlap}</div></div></div>
      <div className="meta ng-muted"><span className="ng-friend__lead">Reading most: </span>{top}</div>
      <Button size="sm" href={href}>See {handle}'s feed</Button>
    </div>
  );
}

export function PageHeader({ title, subtitle, actions }: T.PageHeaderProps) {
  return (
    <div className="ng-pagehead">
      <div><h1 className="title-page">{title}</h1>{subtitle && <div className="body ng-muted">{subtitle}</div>}</div>
      {actions && <div className="ng-pagehead__actions">{actions}</div>}
    </div>
  );
}

export function SideNav({ items, active, footer }: T.SideNavProps) {
  return (
    <nav className="ng-nav nav" aria-label="Main">
      {items.map((it) => (
        <a key={it.key} href={it.href} className={cx('ng-nav__item', it.key === active && 'ng-nav__item--on')} aria-current={it.key === active ? 'page' : undefined}><Icon name={it.icon} />{it.label}</a>
      ))}
      {footer && <div className="ng-nav__footer meta">{footer}</div>}
    </nav>
  );
}

export function AppShell({ handle, visibility = 'Public feed', nav, homeHref = '#', children }: T.AppShellProps) {
  return (
    <div className="ng-shell">
      <div className="ng-shell__inner">
        <header className="ng-shell__header">
          <a className="ng-shell__home" href={homeHref}><Logo /></a>
          <div className="ng-shell__user table"><span className="ng-shell__vis">{visibility}</span>{handle}</div>
        </header>
        <div className="ng-shell__body">
          {nav}
          <main className="ng-shell__main">{children}</main>
        </div>
      </div>
    </div>
  );
}
