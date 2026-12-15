import type * as React from 'react';

export type IconName =
  | 'like' | 'dislike' | 'save' | 'agent' | 'plus' | 'check' | 'pause' | 'trash' | 'send' | 'back' | 'warn'
  | 'search' | 'stream' | 'sources' | 'friends' | 'stats' | 'settings' | 'lock' | 'shuffle' | 'open' | 'down';

export interface IconProps { name: IconName; /** Box size in px. Default 18. */ size?: number }

export interface LogoProps { /** Show the lowercase wordmark next to the ghost. Default true. */ wordmark?: boolean; /** Height of the ghost in px. Default 28. */ size?: number }

export interface ButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
  /** secondary is the default. primary at most once per screen. danger only for destructive account actions. */
  variant?: 'secondary' | 'primary' | 'danger';
  size?: 'md' | 'sm';
  /** Icon shown before the label. */
  icon?: IconName;
  /** Fully rounded, for quick answers only. */
  pill?: boolean;
  /** Renders a link styled as a button. */
  href?: string;
}

export interface IconButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
  icon: IconName;
  /** Required accessible name, for example "Like: more like this". */
  label: string;
  /** Toggle state. Sets aria-pressed and the accent fill. */
  pressed?: boolean;
  /** ghost (no border) inside tiles, outline next to inputs. */
  variant?: 'ghost' | 'outline';
  href?: string;
}

export interface SegmentedOption { value: string; label: string }
export interface SegmentedControlProps { /** Accessible name of the group. */ label: string; options: SegmentedOption[]; value: string; onChange?: (value: string) => void }

export interface TextFieldProps extends React.InputHTMLAttributes<HTMLInputElement> { label: string; /** Keep the label for screen readers only (search boxes). */ hideLabel?: boolean; hint?: string }
export interface SelectFieldProps extends React.SelectHTMLAttributes<HTMLSelectElement> { label: string; options: SegmentedOption[] }
export interface CheckboxProps extends React.InputHTMLAttributes<HTMLInputElement> { label: React.ReactNode; /** Second line in ink-muted, for example when a rule was made. */ description?: React.ReactNode }
export interface OptionCardProps { title: string; description?: React.ReactNode; name: string; selected?: boolean; /** Shows the Private plan chip and disables the option. */ locked?: boolean; onSelect?: () => void }
export interface SliderProps { label: string; value: number; min?: number; max?: number; onChange?: (value: number) => void }

export interface CardProps extends React.HTMLAttributes<HTMLElement> { /** Inner padding. Default md (20px). none for cards with their own sections. */ padding?: 'none' | 'sm' | 'md'; as?: 'section' | 'div' | 'article' }
export interface ChipProps { /** neutral for tags, accent for the matched topic or New, lock for paid features. */ tone?: 'neutral' | 'accent' | 'lock'; children?: React.ReactNode }
export type AvatarTone = 'accent' | 'violet' | 'sun' | 'ink';
export interface AvatarProps { initial: string; tone?: AvatarTone; size?: 'md' | 'sm' }
export interface StatusBadgeProps { status: 'ok' | 'warn' | 'agent'; children?: React.ReactNode }

export interface SignalBarsProps { /** Each 1 to 100. */ facts: number; hype: number; ai: number }
export type CoverPalette = 'dawn' | 'mint' | 'lilac' | 'harbour' | 'ember' | 'mist';
export interface CoverArtProps {
  /** The article's og:image URL. Missing, or failing to load, shows the generated picture instead. */
  image?: string;
  /** Alt text for the image. Default empty: the story title next to it already names the story. */
  alt?: string;
  /** Palette of the generated picture. Its sky colour also shows while an image loads. */
  palette?: CoverPalette; /** Horizontal position of the sun, 0 to 100. */ sunX?: number; /** CSS height. Ignored when side is set. */ height?: string; /** Fill the left 38% of a side tile. */ side?: boolean }

export interface Story {
  id: string; source: string; time: string; readTime: string; title: string;
  /** One or two sentences: what the story says. */
  what: string;
  /** One sentence: why it is in this person's feed. */
  why: string;
  tags?: string[];
  facts: number; hype: number; ai: number;
  /** The article's og:image URL. Without it, or when it fails to load, the tile shows the generated cover. */
  image?: string;
  palette?: CoverPalette; sunX?: number; href?: string;
}
export type TileVariant = 'feature' | 'tall' | 'side' | 'small' | 'text';
export interface StoryTileProps {
  story: Story; variant?: TileVariant;
  liked?: boolean; disliked?: boolean; saved?: boolean;
  onLike?: () => void; onDislike?: () => void; onSave?: () => void;
  /** Link to the agent screen for this story. */
  agentHref?: string;
  style?: React.CSSProperties;
}
export interface MosaicProps {
  /** In match order: the first story gets the biggest tile. Up to 7 per block. */
  stories: Story[];
  /** One of three fixed arrangements. */
  layout?: 0 | 1 | 2;
  /** Per-story tile props (liked, onLike and so on). */
  tileProps?: (story: Story) => Partial<StoryTileProps>;
}

export interface StatTileProps { label: string; value: React.ReactNode; note?: string }
export interface FunnelStep { label: string; value: number }
export interface FunnelChartProps { /** First step is the whole. */ steps: FunnelStep[] }
export interface DayDatum { label: string; total: number; part: number }
export interface DailyBarsProps { days: DayDatum[]; totalLabel?: string; partLabel?: string }
export interface SignalCompareRow {
  signal: 'facts' | 'hype' | 'ai'; value: number; reference: number;
  /** The person's own limit for this signal, 1 to 100. Adds a round handle on the bar. Facts is a lower limit (hide below); Hype and AI are upper limits (hide above). */
  preference?: number;
}
export interface SignalCompareProps {
  rows: SignalCompareRow[]; valueLabel?: string; referenceLabel?: string;
  /** Word for the handle in the row's text. Default "your limit". */
  preferenceLabel?: string;
  /** Called while a handle is dragged or moved with the arrow keys. Without it the handles are shown but cannot be moved. */
  onPreferenceChange?: (signal: 'facts' | 'hype' | 'ai', value: number) => void;
}
export interface TableColumn { key: string; label: string; align?: 'left' | 'right'; /** Width in percent. */ width?: number }
export interface DataTableProps { columns: TableColumn[]; rows: Array<Record<string, React.ReactNode>>; footer?: Record<string, React.ReactNode>; /** Column whose cells are row headers. Default: the first. */ rowHeader?: string; minWidth?: number }

export interface ChatBubbleProps { from: 'agent' | 'user'; children?: React.ReactNode }
export interface ProposalOptionProps { title: string; description: string; /** What the change would have done, in numbers. */ effect?: string; applied?: boolean; onApply?: () => void }
export interface ComposerProps { /** Accessible name of the input. */ label: string; value: string; onChange?: (value: string) => void; onSubmit?: (value: string) => void; placeholder?: string; quickReplies?: string[] }
export interface CommentProps { who: string; initial: string; tone?: AvatarTone; children?: React.ReactNode }
export interface FriendCardProps { handle: string; initial: string; tone?: AvatarTone; /** For example "9 sources · 3 in common". */ overlap: string; /** Sources they read most. */ top: string; href?: string }

export interface PageHeaderProps { title: string; subtitle?: React.ReactNode; actions?: React.ReactNode }
export interface NavItem { key: string; label: string; icon: IconName; href: string }
export interface SideNavProps { items: NavItem[]; active: string; footer?: React.ReactNode }
export interface AppShellProps { handle: string; /** Shown as a chip next to the handle. */ visibility?: 'Public feed' | 'Private feed'; nav: React.ReactNode; homeHref?: string; children?: React.ReactNode }

/** [variant, grid-column, grid-row] per rank, for each of the three mosaic arrangements. */
export declare const MOSAIC_LAYOUTS: Array<Array<[TileVariant, string, string]>>;
export declare function AppShell(props: AppShellProps): React.ReactElement;
export declare function SideNav(props: SideNavProps): React.ReactElement;
export declare function PageHeader(props: PageHeaderProps): React.ReactElement;
export declare function Logo(props: LogoProps): React.ReactElement;
export declare function Button(props: ButtonProps): React.ReactElement;
export declare function IconButton(props: IconButtonProps): React.ReactElement;
export declare function SegmentedControl(props: SegmentedControlProps): React.ReactElement;
export declare function TextField(props: TextFieldProps): React.ReactElement;
export declare function SelectField(props: SelectFieldProps): React.ReactElement;
export declare function Checkbox(props: CheckboxProps): React.ReactElement;
export declare function OptionCard(props: OptionCardProps): React.ReactElement;
export declare function Slider(props: SliderProps): React.ReactElement;
export declare function Card(props: CardProps): React.ReactElement;
export declare function Chip(props: ChipProps): React.ReactElement;
export declare function Avatar(props: AvatarProps): React.ReactElement;
export declare function StatusBadge(props: StatusBadgeProps): React.ReactElement;
export declare function Icon(props: IconProps): React.ReactElement;
export declare function SignalBars(props: SignalBarsProps): React.ReactElement;
export declare function CoverArt(props: CoverArtProps): React.ReactElement;
export declare function StoryTile(props: StoryTileProps): React.ReactElement;
export declare function Mosaic(props: MosaicProps): React.ReactElement;
export declare function StatTile(props: StatTileProps): React.ReactElement;
export declare function FunnelChart(props: FunnelChartProps): React.ReactElement;
export declare function DailyBars(props: DailyBarsProps): React.ReactElement;
export declare function SignalCompare(props: SignalCompareProps): React.ReactElement;
export declare function DataTable(props: DataTableProps): React.ReactElement;
export declare function ChatBubble(props: ChatBubbleProps): React.ReactElement;
export declare function ProposalOption(props: ProposalOptionProps): React.ReactElement;
export declare function Composer(props: ComposerProps): React.ReactElement;
export declare function Comment(props: CommentProps): React.ReactElement;
export declare function FriendCard(props: FriendCardProps): React.ReactElement;
declare global { interface Window { NewsGeister: { AppShell: typeof AppShell; SideNav: typeof SideNav; PageHeader: typeof PageHeader; Logo: typeof Logo; Button: typeof Button; IconButton: typeof IconButton; SegmentedControl: typeof SegmentedControl; TextField: typeof TextField; SelectField: typeof SelectField; Checkbox: typeof Checkbox; OptionCard: typeof OptionCard; Slider: typeof Slider; Card: typeof Card; Chip: typeof Chip; Avatar: typeof Avatar; StatusBadge: typeof StatusBadge; Icon: typeof Icon; SignalBars: typeof SignalBars; CoverArt: typeof CoverArt; StoryTile: typeof StoryTile; Mosaic: typeof Mosaic; StatTile: typeof StatTile; FunnelChart: typeof FunnelChart; DailyBars: typeof DailyBars; SignalCompare: typeof SignalCompare; DataTable: typeof DataTable; ChatBubble: typeof ChatBubble; ProposalOption: typeof ProposalOption; Composer: typeof Composer; Comment: typeof Comment; FriendCard: typeof FriendCard } } }
