import * as React from 'react';
import type * as T from './types';

export const cx = (...parts: Array<string | false | null | undefined>) => parts.filter(Boolean).join(' ');

let uid = 0;
const useId = (given?: string) => React.useMemo(() => given || 'ng-' + ++uid, [given]);

/* Icons: 16-unit grid, 1.5 stroke, round caps and joins, drawn in currentColor. */
const ICONS: Record<T.IconName, string[]> = {
  like: ['M5 7l3-5c1.5 0 2 1 2 2v2h3l-1 7H5zM5 7H2v6h3'],
  dislike: ['M11 9l-3 5c-1.5 0-2-1-2-2v-2H3l1-7h7zM11 9h3V3h-3'],
  save: ['M4 2h8v12l-4-3-4 3z'],
  agent: ['M2 3h12v8H8l-3 3v-3H2z'],
  plus: ['M8 3v10M3 8h10'],
  check: ['M3 8.5l3.5 3.5L13 4.5'],
  pause: ['M5 3v10M11 3v10'],
  trash: ['M3 4h10M6 4V2h4v2M4.5 4l.5 10h6l.5-10'],
  send: ['M2 8l12-6-5 12-2-5z'],
  back: ['M10 3L5 8l5 5'],
  warn: ['M8 2l6.5 11.5h-13zM8 6.5v3M8 11.5v.5'],
  search: ['M11.5 7a4.5 4.5 0 1 1-9 0a4.5 4.5 0 0 1 9 0z', 'M10.5 10.5L14 14'],
  stream: ['M2 4h12M2 8h12M2 12h8'],
  sources: ['M3 8a5 5 0 0 1 5 5M3 3a10 10 0 0 1 10 10', 'M4.5 12.5a1 1 0 1 1-2 0a1 1 0 0 1 2 0z'],
  friends: ['M8.5 5.5a2.5 2.5 0 1 1-5 0a2.5 2.5 0 0 1 5 0z', 'M1.5 14a4.5 4.5 0 0 1 9 0M11 3.5a2.5 2.5 0 0 1 0 5M14.5 14a4.5 4.5 0 0 0-2-3.7'],
  stats: ['M2 14h12M4 14V8M8 14V3M12 14v-4'],
  settings: ['M10.5 8a2.5 2.5 0 1 1-5 0a2.5 2.5 0 0 1 5 0z', 'M8 1v2M8 13v2M1 8h2M13 8h2'],
  lock: ['M4 7h8v7H4zM5.5 7V5a2.5 2.5 0 0 1 5 0v2'],
  shuffle: ['M1 4h3l6 8h5M1 12h3l1.5-2M8.5 6L10 4h5M13 2l2 2-2 2M13 10l2 2-2 2'],
  open: ['M6 3H3v10h10v-3M9 3h4v4M13 3L7 9'],
  down: ['M4 6l4 4 4-4'],
};

export function Icon({ name, size = 18 }: T.IconProps) {
  return (
    <svg className="ng-icon" aria-hidden="true" width={size} height={size} viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round">
      {(ICONS[name] || []).map((d, i) => <path key={i} d={d} />)}
    </svg>
  );
}

export function Logo({ wordmark = true, size = 28 }: T.LogoProps) {
  return (
    <span className="ng-logo">
      {/* The ghost reads an open newspaper held in front of it, set to the right so the ghost's left edge shows. */}
      <svg aria-hidden={wordmark ? 'true' : undefined} role={wordmark ? undefined : 'img'} aria-label={wordmark ? undefined : 'NewsGeister'} width={Math.round(size * 124 / 130)} height={size} viewBox="0 0 124 130">
        <path className="ng-logo__body" d="M20 60a40 40 0 0 1 80 0v55l-13-10-13 10-14-10-14 10-13-10-13 10z" />
        <circle className="ng-logo__eye" cx="48" cy="52" r="7" />
        <circle className="ng-logo__eye" cx="72" cy="52" r="7" />
        <path className="ng-logo__paper" d="M38 69l37 7 37-7v34l-37 7-37-7z" strokeWidth="4" strokeLinejoin="round" />
        <path className="ng-logo__print" d="M75 76v34" strokeWidth="3" />
        <path className="ng-logo__print" d="M45 81l23 4.4" strokeWidth="5" strokeLinecap="round" />
        <path className="ng-logo__print" d="M45 90.5l23 4.4M45 98.5l14 2.7M82 102.5l23-4.4" strokeWidth="3" strokeLinecap="round" />
        <path className="ng-logo__photo" d="M82 84.5l23-4.4v11l-23 4.4z" />
        <circle className="ng-logo__hand" cx="38" cy="87" r="6" strokeWidth="2" />
        <circle className="ng-logo__hand" cx="112" cy="87" r="6" strokeWidth="2" />
      </svg>
      {wordmark && <span className="ng-logo__word wordmark">newsgeister</span>}
    </span>
  );
}

export function Button({ variant = 'secondary', size = 'md', icon, pill, href, className, children, ...rest }: T.ButtonProps) {
  const cls = cx('ng-btn', 'button', 'ng-btn--' + variant, size === 'sm' && 'ng-btn--sm', pill && 'ng-btn--pill', className);
  const body = <>{icon && <Icon name={icon} size={16} />}{children}</>;
  if (href) return <a className={cls} href={href}>{body}</a>;
  return <button type="button" className={cls} {...rest}>{body}</button>;
}

export function IconButton({ icon, label, pressed, variant = 'ghost', href, className, ...rest }: T.IconButtonProps) {
  const cls = cx('ng-iconbtn', 'ng-iconbtn--' + variant, className);
  if (href) return <a className={cls} href={href} aria-label={label}><Icon name={icon} /></a>;
  return <button type="button" className={cls} aria-label={label} aria-pressed={pressed === undefined ? undefined : pressed} {...rest}><Icon name={icon} /></button>;
}

/* The selection is a thumb that slides to the pressed option. Until it is measured
   (server render, first paint) the pressed option carries the fill itself. */
export function SegmentedControl({ label, options, value, onChange }: T.SegmentedControlProps) {
  const ref = React.useRef<HTMLDivElement>(null);
  const [thumb, setThumb] = React.useState<{ x: number; w: number } | null>(null);
  React.useLayoutEffect(() => {
    const group = ref.current;
    if (!group) return;
    const place = () => {
      const on = group.querySelector<HTMLElement>('.ng-seg__btn[aria-pressed="true"]');
      const next = on ? { x: on.offsetLeft, w: on.offsetWidth } : null;
      setThumb((prev) => (prev && next && prev.x === next.x && prev.w === next.w) || prev === next ? prev : next);
    };
    place();
    if (typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(place);
    ro.observe(group);
    return () => ro.disconnect();
  }, [value, options]);
  return (
    <div ref={ref} className={cx('ng-seg', thumb && 'ng-seg--sliding')} role="group" aria-label={label}>
      {thumb && <span className="ng-seg__thumb" aria-hidden="true" style={{ width: thumb.w, transform: `translateX(${thumb.x}px)` }} />}
      {options.map((o) => (
        <button key={o.value} type="button" className="ng-seg__btn button" aria-pressed={o.value === value} onClick={() => onChange && onChange(o.value)}>{o.label}</button>
      ))}
    </div>
  );
}

export function TextField({ label, hideLabel, hint, id, className, ...rest }: T.TextFieldProps) {
  const fid = useId(id);
  return (
    <div className={cx('ng-field', className)}>
      <label htmlFor={fid} className={cx('ng-field__label', 'label', hideLabel && 'ng-sr')}>{label}</label>
      <input id={fid} className="ng-input body" {...rest} />
      {hint && <div className="ng-field__hint meta">{hint}</div>}
    </div>
  );
}

export function SelectField({ label, options, id, className, ...rest }: T.SelectFieldProps) {
  const fid = useId(id);
  return (
    <div className={cx('ng-field', className)}>
      <label htmlFor={fid} className="ng-field__label label">{label}</label>
      <div className="ng-select">
        <select id={fid} className="ng-input ng-select__input body" {...rest}>
          {options.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
        </select>
        <span className="ng-select__caret" aria-hidden="true"><Icon name="down" /></span>
      </div>
    </div>
  );
}

export function Checkbox({ label, description, className, ...rest }: T.CheckboxProps) {
  return (
    <label className={cx('ng-check', 'body', className)}>
      <input type="checkbox" {...rest} />
      <span>{label}{description && <span className="ng-check__desc meta">{description}</span>}</span>
    </label>
  );
}

export function OptionCard({ title, description, name, selected, locked, onSelect }: T.OptionCardProps) {
  return (
    <label className={cx('ng-option', 'body', selected && 'ng-option--on')}>
      <input type="radio" name={name} checked={!!selected} disabled={locked} onChange={() => onSelect && onSelect()} />
      <span>
        <span className="body-strong">{title}</span>{locked && <> <Chip tone="lock">Private plan</Chip></>}
        {description && <span className="ng-check__desc meta">{description}</span>}
      </span>
    </label>
  );
}

export function Slider({ label, value, min = 1, max = 100, onChange }: T.SliderProps) {
  const fid = useId();
  return (
    <div className="ng-slider">
      <label htmlFor={fid} className="ng-slider__label body"><span>{label}</span><span className="body-strong">{value}</span></label>
      <input id={fid} type="range" min={min} max={max} value={value} onChange={(e) => onChange && onChange(Number(e.target.value))} />
    </div>
  );
}

export function Card({ padding = 'md', as = 'section', className, children, ...rest }: T.CardProps) {
  const Tag = as as any;
  return <Tag className={cx('ng-card', 'ng-card--' + padding, className)} {...rest}>{children}</Tag>;
}

export function Chip({ tone = 'neutral', children }: T.ChipProps) {
  return <span className={cx('ng-chip', 'caption', 'ng-chip--' + tone)}>{tone === 'lock' && <Icon name="lock" size={12} />}{children}</span>;
}

export function Avatar({ initial, tone = 'accent', size = 'md' }: T.AvatarProps) {
  return <span aria-hidden="true" className={cx('ng-avatar', size === 'sm' ? 'caption' : 'body-strong', 'ng-avatar--' + tone, size === 'sm' && 'ng-avatar--sm')}>{initial}</span>;
}

export function StatusBadge({ status, children }: T.StatusBadgeProps) {
  const icon: T.IconName = status === 'ok' ? 'check' : status === 'warn' ? 'warn' : 'agent';
  return <span className={cx('ng-status', 'table', 'ng-status--' + status)}><Icon name={icon} size={14} />{children}</span>;
}
