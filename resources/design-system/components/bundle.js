/* @ds-bundle: {"format":4,"namespace":"NewsGeister","components":[{"name":"AppShell"},{"name":"SideNav"},{"name":"PageHeader"},{"name":"Logo"},{"name":"Button"},{"name":"IconButton"},{"name":"SegmentedControl"},{"name":"TextField"},{"name":"SelectField"},{"name":"Checkbox"},{"name":"OptionCard"},{"name":"Slider"},{"name":"Card"},{"name":"Chip"},{"name":"Avatar"},{"name":"StatusBadge"},{"name":"Icon"},{"name":"SignalBars"},{"name":"CoverArt"},{"name":"StoryTile"},{"name":"Mosaic"},{"name":"StatTile"},{"name":"FunnelChart"},{"name":"DailyBars"},{"name":"SignalCompare"},{"name":"DataTable"},{"name":"ChatBubble"},{"name":"ProposalOption"},{"name":"Composer"},{"name":"Comment"},{"name":"FriendCard"}]} */
(() => {
  var __create = Object.create;
  var __defProp = Object.defineProperty;
  var __getOwnPropDesc = Object.getOwnPropertyDescriptor;
  var __getOwnPropNames = Object.getOwnPropertyNames;
  var __getProtoOf = Object.getPrototypeOf;
  var __hasOwnProp = Object.prototype.hasOwnProperty;
  var __commonJS = (cb, mod) => function __require() {
    return mod || (0, cb[__getOwnPropNames(cb)[0]])((mod = { exports: {} }).exports, mod), mod.exports;
  };
  var __export = (target, all) => {
    for (var name in all)
      __defProp(target, name, { get: all[name], enumerable: true });
  };
  var __copyProps = (to, from, except, desc) => {
    if (from && typeof from === "object" || typeof from === "function") {
      for (let key of __getOwnPropNames(from))
        if (!__hasOwnProp.call(to, key) && key !== except)
          __defProp(to, key, { get: () => from[key], enumerable: !(desc = __getOwnPropDesc(from, key)) || desc.enumerable });
    }
    return to;
  };
  var __toESM = (mod, isNodeMode, target) => (target = mod != null ? __create(__getProtoOf(mod)) : {}, __copyProps(
    // If the importer is in node compatibility mode or this is not an ESM
    // file that has been converted to a CommonJS file using a Babel-
    // compatible transform (i.e. "__esModule" has not been set), then set
    // "default" to the CommonJS "module.exports" for node compatibility.
    isNodeMode || !mod || !mod.__esModule ? __defProp(target, "default", { value: mod, enumerable: true }) : target,
    mod
  ));

  // react-shim.cjs
  var require_react_shim = __commonJS({
    "react-shim.cjs"(exports, module) {
      module.exports = window.React;
    }
  });

  // src/index.ts
  var src_exports = {};
  __export(src_exports, {
    AppShell: () => AppShell,
    Avatar: () => Avatar,
    Button: () => Button,
    Card: () => Card,
    ChatBubble: () => ChatBubble,
    Checkbox: () => Checkbox,
    Chip: () => Chip,
    Comment: () => Comment,
    Composer: () => Composer,
    CoverArt: () => CoverArt,
    DailyBars: () => DailyBars,
    DataTable: () => DataTable,
    FriendCard: () => FriendCard,
    FunnelChart: () => FunnelChart,
    Icon: () => Icon,
    IconButton: () => IconButton,
    Logo: () => Logo,
    MOSAIC_LAYOUTS: () => MOSAIC_LAYOUTS,
    Mosaic: () => Mosaic,
    OptionCard: () => OptionCard,
    PageHeader: () => PageHeader,
    ProposalOption: () => ProposalOption,
    SegmentedControl: () => SegmentedControl,
    SelectField: () => SelectField,
    SideNav: () => SideNav,
    SignalBars: () => SignalBars,
    SignalCompare: () => SignalCompare,
    Slider: () => Slider,
    StatTile: () => StatTile,
    StatusBadge: () => StatusBadge,
    StoryTile: () => StoryTile,
    TextField: () => TextField
  });

  // src/core.tsx
  var React = __toESM(require_react_shim());
  var cx = (...parts) => parts.filter(Boolean).join(" ");
  var uid = 0;
  var useId = (given) => React.useMemo(() => given || "ng-" + ++uid, [given]);
  var ICONS = {
    like: ["M5 7l3-5c1.5 0 2 1 2 2v2h3l-1 7H5zM5 7H2v6h3"],
    dislike: ["M11 9l-3 5c-1.5 0-2-1-2-2v-2H3l1-7h7zM11 9h3V3h-3"],
    save: ["M4 2h8v12l-4-3-4 3z"],
    agent: ["M2 3h12v8H8l-3 3v-3H2z"],
    plus: ["M8 3v10M3 8h10"],
    check: ["M3 8.5l3.5 3.5L13 4.5"],
    pause: ["M5 3v10M11 3v10"],
    trash: ["M3 4h10M6 4V2h4v2M4.5 4l.5 10h6l.5-10"],
    send: ["M2 8l12-6-5 12-2-5z"],
    back: ["M10 3L5 8l5 5"],
    warn: ["M8 2l6.5 11.5h-13zM8 6.5v3M8 11.5v.5"],
    search: ["M11.5 7a4.5 4.5 0 1 1-9 0a4.5 4.5 0 0 1 9 0z", "M10.5 10.5L14 14"],
    stream: ["M2 4h12M2 8h12M2 12h8"],
    sources: ["M3 8a5 5 0 0 1 5 5M3 3a10 10 0 0 1 10 10", "M4.5 12.5a1 1 0 1 1-2 0a1 1 0 0 1 2 0z"],
    friends: ["M8.5 5.5a2.5 2.5 0 1 1-5 0a2.5 2.5 0 0 1 5 0z", "M1.5 14a4.5 4.5 0 0 1 9 0M11 3.5a2.5 2.5 0 0 1 0 5M14.5 14a4.5 4.5 0 0 0-2-3.7"],
    stats: ["M2 14h12M4 14V8M8 14V3M12 14v-4"],
    settings: ["M10.5 8a2.5 2.5 0 1 1-5 0a2.5 2.5 0 0 1 5 0z", "M8 1v2M8 13v2M1 8h2M13 8h2"],
    lock: ["M4 7h8v7H4zM5.5 7V5a2.5 2.5 0 0 1 5 0v2"],
    shuffle: ["M1 4h3l6 8h5M1 12h3l1.5-2M8.5 6L10 4h5M13 2l2 2-2 2M13 10l2 2-2 2"],
    open: ["M6 3H3v10h10v-3M9 3h4v4M13 3L7 9"],
    down: ["M4 6l4 4 4-4"]
  };
  function Icon({ name, size = 18 }) {
    return /* @__PURE__ */ React.createElement("svg", { className: "ng-icon", "aria-hidden": "true", width: size, height: size, viewBox: "0 0 16 16", fill: "none", stroke: "currentColor", strokeWidth: "1.5", strokeLinecap: "round", strokeLinejoin: "round" }, (ICONS[name] || []).map((d, i) => /* @__PURE__ */ React.createElement("path", { key: i, d })));
  }
  function Logo({ wordmark = true, size = 28 }) {
    return /* @__PURE__ */ React.createElement("span", { className: "ng-logo" }, /* @__PURE__ */ React.createElement("svg", { "aria-hidden": wordmark ? "true" : void 0, role: wordmark ? void 0 : "img", "aria-label": wordmark ? void 0 : "NewsGeister", width: Math.round(size * 124 / 130), height: size, viewBox: "0 0 124 130" }, /* @__PURE__ */ React.createElement("path", { className: "ng-logo__body", d: "M20 60a40 40 0 0 1 80 0v55l-13-10-13 10-14-10-14 10-13-10-13 10z" }), /* @__PURE__ */ React.createElement("circle", { className: "ng-logo__eye", cx: "48", cy: "52", r: "7" }), /* @__PURE__ */ React.createElement("circle", { className: "ng-logo__eye", cx: "72", cy: "52", r: "7" }), /* @__PURE__ */ React.createElement("path", { className: "ng-logo__paper", d: "M38 69l37 7 37-7v34l-37 7-37-7z", strokeWidth: "4", strokeLinejoin: "round" }), /* @__PURE__ */ React.createElement("path", { className: "ng-logo__print", d: "M75 76v34", strokeWidth: "3" }), /* @__PURE__ */ React.createElement("path", { className: "ng-logo__print", d: "M45 81l23 4.4", strokeWidth: "5", strokeLinecap: "round" }), /* @__PURE__ */ React.createElement("path", { className: "ng-logo__print", d: "M45 90.5l23 4.4M45 98.5l14 2.7M82 102.5l23-4.4", strokeWidth: "3", strokeLinecap: "round" }), /* @__PURE__ */ React.createElement("path", { className: "ng-logo__photo", d: "M82 84.5l23-4.4v11l-23 4.4z" }), /* @__PURE__ */ React.createElement("circle", { className: "ng-logo__hand", cx: "38", cy: "87", r: "6", strokeWidth: "2" }), /* @__PURE__ */ React.createElement("circle", { className: "ng-logo__hand", cx: "112", cy: "87", r: "6", strokeWidth: "2" })), wordmark && /* @__PURE__ */ React.createElement("span", { className: "ng-logo__word wordmark" }, "newsgeister"));
  }
  function Button({ variant = "secondary", size = "md", icon, pill, href, className, children, ...rest }) {
    const cls = cx("ng-btn", "button", "ng-btn--" + variant, size === "sm" && "ng-btn--sm", pill && "ng-btn--pill", className);
    const body = /* @__PURE__ */ React.createElement(React.Fragment, null, icon && /* @__PURE__ */ React.createElement(Icon, { name: icon, size: 16 }), children);
    if (href) return /* @__PURE__ */ React.createElement("a", { className: cls, href }, body);
    return /* @__PURE__ */ React.createElement("button", { type: "button", className: cls, ...rest }, body);
  }
  function IconButton({ icon, label, pressed, variant = "ghost", href, className, ...rest }) {
    const cls = cx("ng-iconbtn", "ng-iconbtn--" + variant, className);
    if (href) return /* @__PURE__ */ React.createElement("a", { className: cls, href, "aria-label": label }, /* @__PURE__ */ React.createElement(Icon, { name: icon }));
    return /* @__PURE__ */ React.createElement("button", { type: "button", className: cls, "aria-label": label, "aria-pressed": pressed === void 0 ? void 0 : pressed, ...rest }, /* @__PURE__ */ React.createElement(Icon, { name: icon }));
  }
  function SegmentedControl({ label, options, value, onChange }) {
    const ref = React.useRef(null);
    const [thumb, setThumb] = React.useState(null);
    React.useLayoutEffect(() => {
      const group = ref.current;
      if (!group) return;
      const place = () => {
        const on = group.querySelector('.ng-seg__btn[aria-pressed="true"]');
        const next = on ? { x: on.offsetLeft, w: on.offsetWidth } : null;
        setThumb((prev) => prev && next && prev.x === next.x && prev.w === next.w || prev === next ? prev : next);
      };
      place();
      if (typeof ResizeObserver === "undefined") return;
      const ro = new ResizeObserver(place);
      ro.observe(group);
      return () => ro.disconnect();
    }, [value, options]);
    return /* @__PURE__ */ React.createElement("div", { ref, className: cx("ng-seg", thumb && "ng-seg--sliding"), role: "group", "aria-label": label }, thumb && /* @__PURE__ */ React.createElement("span", { className: "ng-seg__thumb", "aria-hidden": "true", style: { width: thumb.w, transform: `translateX(${thumb.x}px)` } }), options.map((o) => /* @__PURE__ */ React.createElement("button", { key: o.value, type: "button", className: "ng-seg__btn button", "aria-pressed": o.value === value, onClick: () => onChange && onChange(o.value) }, o.label)));
  }
  function TextField({ label, hideLabel, hint, id, className, ...rest }) {
    const fid = useId(id);
    return /* @__PURE__ */ React.createElement("div", { className: cx("ng-field", className) }, /* @__PURE__ */ React.createElement("label", { htmlFor: fid, className: cx("ng-field__label", "label", hideLabel && "ng-sr") }, label), /* @__PURE__ */ React.createElement("input", { id: fid, className: "ng-input body", ...rest }), hint && /* @__PURE__ */ React.createElement("div", { className: "ng-field__hint meta" }, hint));
  }
  function SelectField({ label, options, id, className, ...rest }) {
    const fid = useId(id);
    return /* @__PURE__ */ React.createElement("div", { className: cx("ng-field", className) }, /* @__PURE__ */ React.createElement("label", { htmlFor: fid, className: "ng-field__label label" }, label), /* @__PURE__ */ React.createElement("div", { className: "ng-select" }, /* @__PURE__ */ React.createElement("select", { id: fid, className: "ng-input ng-select__input body", ...rest }, options.map((o) => /* @__PURE__ */ React.createElement("option", { key: o.value, value: o.value }, o.label))), /* @__PURE__ */ React.createElement("span", { className: "ng-select__caret", "aria-hidden": "true" }, /* @__PURE__ */ React.createElement(Icon, { name: "down" }))));
  }
  function Checkbox({ label, description, className, ...rest }) {
    return /* @__PURE__ */ React.createElement("label", { className: cx("ng-check", "body", className) }, /* @__PURE__ */ React.createElement("input", { type: "checkbox", ...rest }), /* @__PURE__ */ React.createElement("span", null, label, description && /* @__PURE__ */ React.createElement("span", { className: "ng-check__desc meta" }, description)));
  }
  function OptionCard({ title, description, name, selected, locked, onSelect }) {
    return /* @__PURE__ */ React.createElement("label", { className: cx("ng-option", "body", selected && "ng-option--on") }, /* @__PURE__ */ React.createElement("input", { type: "radio", name, checked: !!selected, disabled: locked, onChange: () => onSelect && onSelect() }), /* @__PURE__ */ React.createElement("span", null, /* @__PURE__ */ React.createElement("span", { className: "body-strong" }, title), locked && /* @__PURE__ */ React.createElement(React.Fragment, null, " ", /* @__PURE__ */ React.createElement(Chip, { tone: "lock" }, "Private plan")), description && /* @__PURE__ */ React.createElement("span", { className: "ng-check__desc meta" }, description)));
  }
  function Slider({ label, value, min = 1, max = 100, onChange }) {
    const fid = useId();
    return /* @__PURE__ */ React.createElement("div", { className: "ng-slider" }, /* @__PURE__ */ React.createElement("label", { htmlFor: fid, className: "ng-slider__label body" }, /* @__PURE__ */ React.createElement("span", null, label), /* @__PURE__ */ React.createElement("span", { className: "body-strong" }, value)), /* @__PURE__ */ React.createElement("input", { id: fid, type: "range", min, max, value, onChange: (e) => onChange && onChange(Number(e.target.value)) }));
  }
  function Card({ padding = "md", as = "section", className, children, ...rest }) {
    const Tag = as;
    return /* @__PURE__ */ React.createElement(Tag, { className: cx("ng-card", "ng-card--" + padding, className), ...rest }, children);
  }
  function Chip({ tone = "neutral", children }) {
    return /* @__PURE__ */ React.createElement("span", { className: cx("ng-chip", "caption", "ng-chip--" + tone) }, tone === "lock" && /* @__PURE__ */ React.createElement(Icon, { name: "lock", size: 12 }), children);
  }
  function Avatar({ initial, tone = "accent", size = "md" }) {
    return /* @__PURE__ */ React.createElement("span", { "aria-hidden": "true", className: cx("ng-avatar", size === "sm" ? "caption" : "body-strong", "ng-avatar--" + tone, size === "sm" && "ng-avatar--sm") }, initial);
  }
  function StatusBadge({ status, children }) {
    const icon = status === "ok" ? "check" : status === "warn" ? "warn" : "agent";
    return /* @__PURE__ */ React.createElement("span", { className: cx("ng-status", "table", "ng-status--" + status) }, /* @__PURE__ */ React.createElement(Icon, { name: icon, size: 14 }), children);
  }

  // src/product.tsx
  var React2 = __toESM(require_react_shim());
  var SIGNALS = [
    { key: "facts", label: "Facts" },
    { key: "hype", label: "Hype" },
    { key: "ai", label: "AI" }
  ];
  var clamp = (n) => Math.max(0, Math.min(100, n));
  var pct = (a, b) => Math.round(a / b * 100) + "%";
  function SignalBars(props) {
    return /* @__PURE__ */ React2.createElement("div", { className: "ng-signals caption" }, SIGNALS.map((s) => /* @__PURE__ */ React2.createElement("div", { key: s.key, className: "ng-signals__item" }, s.label, " ", props[s.key], /* @__PURE__ */ React2.createElement("div", { className: "ng-signals__track" }, /* @__PURE__ */ React2.createElement("div", { className: "ng-signals__fill ng-signal--" + s.key, style: { width: clamp(props[s.key]) + "%" } })))));
  }
  function CoverArt({ image, alt = "", palette = "dawn", sunX = 60, height = "140px", side }) {
    const [failed, setFailed] = React2.useState(false);
    const img = React2.useRef(null);
    React2.useEffect(() => {
      const el = img.current;
      setFailed(!!(el && el.complete && el.naturalWidth === 0));
    }, [image]);
    const showImage = !!image && !failed;
    return /* @__PURE__ */ React2.createElement("div", { "aria-hidden": showImage && alt ? void 0 : "true", className: cx("ng-cover", "ng-cover--" + palette, side && "ng-cover--side"), style: side ? void 0 : { height } }, showImage ? /* @__PURE__ */ React2.createElement("img", { ref: img, className: "ng-cover__img", src: image, alt, loading: "lazy", referrerPolicy: "no-referrer", onError: () => setFailed(true) }) : /* @__PURE__ */ React2.createElement(React2.Fragment, null, /* @__PURE__ */ React2.createElement("div", { className: "ng-cover__sun", style: { left: clamp(sunX) + "%" } }), /* @__PURE__ */ React2.createElement("div", { className: "ng-cover__near" }), /* @__PURE__ */ React2.createElement("div", { className: "ng-cover__far" })));
  }
  var TILE = {
    feature: { cover: "top", h: "230px", title: "tile-title-xl", what: true, tags: true, why: true },
    tall: { cover: "top", h: "170px", title: "tile-title-lg", what: true, tags: true, why: true },
    side: { cover: "side", h: "0", title: "tile-title-lg", what: true, tags: false, why: false },
    small: { cover: "top", h: "72px", title: "tile-title-sm", what: false, tags: false, why: false },
    text: { cover: "none", h: "0", title: "tile-title-md", what: false, tags: false, why: true }
  };
  function StoryTile({ story, variant = "tall", liked, disliked, saved, onLike, onDislike, onSave, agentHref, style }) {
    const v = TILE[variant];
    const cover = v.cover === "none" ? null : /* @__PURE__ */ React2.createElement(CoverArt, { image: story.image, palette: story.palette, sunX: story.sunX, height: v.h, side: v.cover === "side" });
    return /* @__PURE__ */ React2.createElement("article", { className: cx("ng-tile", "ng-tile--" + variant), style }, cover, /* @__PURE__ */ React2.createElement("div", { className: "ng-tile__main" }, /* @__PURE__ */ React2.createElement("div", { className: "ng-tile__body" }, /* @__PURE__ */ React2.createElement("div", { className: "meta ng-muted" }, /* @__PURE__ */ React2.createElement("span", { className: "ng-tile__source" }, story.source), " · ", story.time, " · ", story.readTime), /* @__PURE__ */ React2.createElement("h2", { className: cx("ng-tile__title", v.title) }, /* @__PURE__ */ React2.createElement("a", { href: story.href || "#" }, story.title)), v.what && /* @__PURE__ */ React2.createElement("p", { className: "body ng-soft" }, story.what), v.tags && story.tags && story.tags.length > 0 && /* @__PURE__ */ React2.createElement("div", { className: "ng-tile__tags" }, story.tags.map((t, i) => /* @__PURE__ */ React2.createElement(Chip, { key: t, tone: i === 0 ? "accent" : "neutral" }, t))), /* @__PURE__ */ React2.createElement("div", { className: "ng-tile__signals" }, /* @__PURE__ */ React2.createElement(SignalBars, { facts: story.facts, hype: story.hype, ai: story.ai })), v.why && /* @__PURE__ */ React2.createElement("p", { className: "ng-tile__why meta" }, /* @__PURE__ */ React2.createElement("span", { className: "ng-why" }, "Why? "), story.why)), /* @__PURE__ */ React2.createElement("div", { className: "ng-tile__actions" }, /* @__PURE__ */ React2.createElement(IconButton, { icon: "save", label: "Save for later", pressed: !!saved, onClick: onSave }), /* @__PURE__ */ React2.createElement(IconButton, { icon: "like", label: "Like: more like this", pressed: !!liked, onClick: onLike }), /* @__PURE__ */ React2.createElement(IconButton, { icon: "dislike", label: "Dislike: less like this", pressed: !!disliked, onClick: onDislike }), agentHref && /* @__PURE__ */ React2.createElement(IconButton, { icon: "agent", label: "Tell the agent what is wrong with this story", href: agentHref }))));
  }
  var MOSAIC_LAYOUTS = [
    [["feature", "1 / span 4", "1 / span 2"], ["tall", "5 / span 2", "3 / span 2"], ["side", "1 / span 4", "3"], ["text", "5 / span 2", "1"], ["small", "5 / span 2", "2"], ["text", "1 / span 2", "4"], ["small", "3 / span 2", "4"]],
    [["feature", "3 / span 4", "1 / span 2"], ["tall", "1 / span 2", "1 / span 2"], ["side", "1 / span 4", "3"], ["small", "5 / span 2", "3"], ["text", "1 / span 2", "4"], ["small", "3 / span 2", "4"], ["text", "5 / span 2", "4"]],
    [["feature", "1 / span 3", "1 / span 2"], ["side", "4 / span 3", "1"], ["side", "4 / span 3", "2"], ["tall", "1 / span 2", "3 / span 2"], ["tall", "3 / span 2", "3 / span 2"], ["text", "5 / span 2", "3"], ["small", "5 / span 2", "4"]]
  ];
  function Mosaic({ stories, layout = 0, tileProps }) {
    const slots = MOSAIC_LAYOUTS[layout] || MOSAIC_LAYOUTS[0];
    return /* @__PURE__ */ React2.createElement("div", { className: "ng-mosaic" }, stories.slice(0, slots.length).map((story, i) => /* @__PURE__ */ React2.createElement(StoryTile, { key: story.id, story, variant: slots[i][0], style: { gridColumn: slots[i][1], gridRow: slots[i][2] }, ...tileProps ? tileProps(story) : {} })));
  }
  function StatTile({ label, value, note }) {
    return /* @__PURE__ */ React2.createElement("div", { className: "ng-card ng-stat" }, /* @__PURE__ */ React2.createElement("div", { className: "meta ng-muted" }, label), /* @__PURE__ */ React2.createElement("div", { className: "kpi" }, value), note && /* @__PURE__ */ React2.createElement("div", { className: "meta ng-muted" }, note));
  }
  function FunnelChart({ steps }) {
    const whole = steps.length ? steps[0].value : 1;
    return /* @__PURE__ */ React2.createElement("div", { className: "ng-funnel" }, steps.map((s) => /* @__PURE__ */ React2.createElement("div", { key: s.label, className: "ng-funnel__row table", title: s.label + ": " + s.value + ", " + pct(s.value, whole) + " of " + steps[0].label.toLowerCase() }, /* @__PURE__ */ React2.createElement("span", { className: "ng-funnel__label" }, s.label), /* @__PURE__ */ React2.createElement("div", { className: "ng-funnel__plot" }, /* @__PURE__ */ React2.createElement("div", { className: "ng-funnel__bar", style: { width: s.value / whole * 100 + "%" } })), /* @__PURE__ */ React2.createElement("span", { className: "ng-funnel__value" }, s.value, " ", /* @__PURE__ */ React2.createElement("span", { className: "ng-muted" }, pct(s.value, whole))))));
  }
  function DailyBars({ days, totalLabel = "Arrived", partLabel = "Read" }) {
    const [hover, setHover] = React2.useState(-1);
    const max = Math.max(1, ...days.map((d) => d.total));
    const sum = (k) => days.reduce((s, d) => s + d[k], 0);
    const line = (d) => d.label + ": " + d.total + " " + totalLabel.toLowerCase() + ", " + d.part + " " + partLabel.toLowerCase();
    return /* @__PURE__ */ React2.createElement("div", { className: "ng-daily" }, /* @__PURE__ */ React2.createElement("p", { className: "meta ng-muted", "aria-live": "polite" }, hover >= 0 ? line(days[hover]) : sum("total") + " " + totalLabel.toLowerCase() + " and " + sum("part") + " " + partLabel.toLowerCase() + " in " + days.length + " days. Point at a day for its numbers."), /* @__PURE__ */ React2.createElement("div", { className: "ng-legend caption" }, /* @__PURE__ */ React2.createElement("span", null, /* @__PURE__ */ React2.createElement("i", { className: "ng-legend__key ng-legend__key--context" }), totalLabel), /* @__PURE__ */ React2.createElement("span", null, /* @__PURE__ */ React2.createElement("i", { className: "ng-legend__key ng-legend__key--part" }), partLabel)), /* @__PURE__ */ React2.createElement("div", { className: "ng-daily__plot" }, days.map((d, i) => /* @__PURE__ */ React2.createElement("button", { key: d.label, type: "button", className: "ng-daily__col caption", "aria-label": line(d), onMouseEnter: () => setHover(i), onFocus: () => setHover(i), onMouseLeave: () => setHover(-1), onBlur: () => setHover(-1) }, /* @__PURE__ */ React2.createElement("span", null, d.total), /* @__PURE__ */ React2.createElement("div", { className: "ng-daily__total", style: { height: Math.round(d.total / max * 140) + "px" } }, /* @__PURE__ */ React2.createElement("div", { className: "ng-daily__part", style: { height: d.part / d.total * 100 + "%" } }))))), /* @__PURE__ */ React2.createElement("div", { className: "ng-daily__axis caption" }, days.map((d) => /* @__PURE__ */ React2.createElement("span", { key: d.label }, d.label, /* @__PURE__ */ React2.createElement("br", null), /* @__PURE__ */ React2.createElement("b", null, d.part, " ", partLabel.toLowerCase())))));
  }
  var LIMIT = {
    facts: { lower: true, verb: "hide stories below" },
    hype: { lower: false, verb: "turn down stories above" },
    ai: { lower: false, verb: "hide stories above" }
  };
  var HANDLE = 20;
  var handleX = (p) => "calc(" + p + "% + " + (HANDLE / 2 - p * HANDLE / 100) + "px)";
  function SignalCompare({ rows, valueLabel = "you read", referenceLabel = "all arrivals", preferenceLabel = "your limit", onPreferenceChange }) {
    return /* @__PURE__ */ React2.createElement("div", { className: "ng-compare" }, rows.map((r) => {
      const name = SIGNALS.filter((s) => s.key === r.signal)[0].label;
      const has = typeof r.preference === "number";
      const pref = has ? clamp(r.preference) : 0;
      const limit = LIMIT[r.signal];
      return /* @__PURE__ */ React2.createElement("div", { key: r.signal, className: cx("ng-compare__row", has && "ng-compare__row--pref"), title: name + ": " + valueLabel + " " + r.value + ", " + referenceLabel + " " + r.reference + (has ? ", " + preferenceLabel + " " + pref : "") }, /* @__PURE__ */ React2.createElement("div", { className: "ng-compare__head table" }, /* @__PURE__ */ React2.createElement("span", { className: "body-strong" }, name), /* @__PURE__ */ React2.createElement("span", { className: "ng-soft" }, valueLabel, " ", r.value, " · ", referenceLabel, " ", r.reference, has && /* @__PURE__ */ React2.createElement(React2.Fragment, null, " · ", preferenceLabel, " ", pref))), /* @__PURE__ */ React2.createElement("div", { className: "ng-compare__track" }, has && /* @__PURE__ */ React2.createElement("div", { className: "ng-compare__zone", style: limit.lower ? { left: 0, width: handleX(pref) } : { left: handleX(pref), right: 0 } }), /* @__PURE__ */ React2.createElement("div", { className: "ng-compare__fill ng-signal--" + r.signal, style: { width: clamp(r.value) + "%" } }), /* @__PURE__ */ React2.createElement("div", { className: "ng-compare__tick", style: { left: clamp(r.reference) + "%" } }), has && /* @__PURE__ */ React2.createElement(
        "input",
        {
          className: "ng-compare__range",
          type: "range",
          min: 1,
          max: 100,
          value: pref,
          disabled: !onPreferenceChange,
          "aria-label": name + ": " + limit.verb,
          "aria-valuetext": limit.verb + " " + pref,
          onChange: (e) => onPreferenceChange && onPreferenceChange(r.signal, Number(e.target.value))
        }
      )));
    }));
  }
  function DataTable({ columns, rows, footer, rowHeader, minWidth = 560 }) {
    const head = rowHeader || columns[0] && columns[0].key;
    const cell = (c, row, foot) => {
      const cls = cx("table", c.align === "right" && "ng-table__num", foot && "ng-table__foot");
      return c.key === head ? /* @__PURE__ */ React2.createElement("th", { key: c.key, scope: "row", className: cls }, row[c.key]) : /* @__PURE__ */ React2.createElement("td", { key: c.key, className: cls }, row[c.key]);
    };
    return /* @__PURE__ */ React2.createElement("div", { className: "ng-table__scroll" }, /* @__PURE__ */ React2.createElement("table", { className: "ng-table", style: { minWidth } }, /* @__PURE__ */ React2.createElement("thead", null, /* @__PURE__ */ React2.createElement("tr", null, columns.map((c) => /* @__PURE__ */ React2.createElement("th", { key: c.key, scope: "col", className: cx("caption", c.align === "right" && "ng-table__num"), style: c.width ? { width: c.width + "%" } : void 0 }, c.label)))), /* @__PURE__ */ React2.createElement("tbody", null, rows.map((row, i) => /* @__PURE__ */ React2.createElement("tr", { key: i }, columns.map((c) => cell(c, row))))), footer && /* @__PURE__ */ React2.createElement("tfoot", null, /* @__PURE__ */ React2.createElement("tr", null, columns.map((c) => cell(c, footer, true))))));
  }
  function ChatBubble({ from, children }) {
    return /* @__PURE__ */ React2.createElement("div", { className: cx("ng-bubble", "body", "ng-bubble--" + from) }, children);
  }
  function ProposalOption({ title, description, effect, applied, onApply }) {
    return /* @__PURE__ */ React2.createElement("div", { className: cx("ng-proposal", applied && "ng-proposal--on") }, /* @__PURE__ */ React2.createElement("div", { className: "ng-proposal__text" }, /* @__PURE__ */ React2.createElement("div", { className: "body-strong" }, title), /* @__PURE__ */ React2.createElement("div", { className: "table ng-soft" }, description), effect && /* @__PURE__ */ React2.createElement("div", { className: "meta ng-muted" }, effect)), /* @__PURE__ */ React2.createElement(Button, { "aria-pressed": !!applied, onClick: onApply }, applied ? "Applied" : "Apply"));
  }
  function Composer({ label, value, onChange, onSubmit, placeholder, quickReplies }) {
    const send = (text) => {
      const t = text.trim();
      if (t && onSubmit) onSubmit(t);
    };
    return /* @__PURE__ */ React2.createElement("div", { className: "ng-composer" }, quickReplies && quickReplies.length > 0 && /* @__PURE__ */ React2.createElement(React2.Fragment, null, /* @__PURE__ */ React2.createElement("div", { className: "meta ng-muted" }, "Quick answers"), /* @__PURE__ */ React2.createElement("div", { className: "ng-composer__chips" }, quickReplies.map((q) => /* @__PURE__ */ React2.createElement(Button, { key: q, size: "sm", pill: true, onClick: () => send(q) }, q)))), /* @__PURE__ */ React2.createElement("form", { className: "ng-composer__form", onSubmit: (e) => {
      e.preventDefault();
      send(value);
    } }, /* @__PURE__ */ React2.createElement("input", { className: "ng-input body", "aria-label": label, value, placeholder, onChange: (e) => onChange && onChange(e.target.value) }), /* @__PURE__ */ React2.createElement("button", { type: "submit", className: "ng-btn button ng-btn--primary ng-btn--square", "aria-label": "Send" }, /* @__PURE__ */ React2.createElement(Icon, { name: "send" }))));
  }
  function Comment({ who, initial, tone, children }) {
    return /* @__PURE__ */ React2.createElement("div", { className: "ng-comment table" }, /* @__PURE__ */ React2.createElement(Avatar, { initial, tone, size: "sm" }), /* @__PURE__ */ React2.createElement("span", null, /* @__PURE__ */ React2.createElement("span", { className: "body-strong ng-comment__who" }, who), " · ", children));
  }
  function FriendCard({ handle, initial, tone, overlap, top, href = "#" }) {
    return /* @__PURE__ */ React2.createElement("div", { className: "ng-card ng-friend" }, /* @__PURE__ */ React2.createElement("div", { className: "ng-friend__head" }, /* @__PURE__ */ React2.createElement(Avatar, { initial, tone }), /* @__PURE__ */ React2.createElement("div", null, /* @__PURE__ */ React2.createElement("div", { className: "ng-friend__handle tile-title-sm" }, handle), /* @__PURE__ */ React2.createElement("div", { className: "meta ng-muted" }, overlap))), /* @__PURE__ */ React2.createElement("div", { className: "meta ng-muted" }, /* @__PURE__ */ React2.createElement("span", { className: "ng-friend__lead" }, "Reading most: "), top), /* @__PURE__ */ React2.createElement(Button, { size: "sm", href }, "See ", handle, "'s feed"));
  }
  function PageHeader({ title, subtitle, actions }) {
    return /* @__PURE__ */ React2.createElement("div", { className: "ng-pagehead" }, /* @__PURE__ */ React2.createElement("div", null, /* @__PURE__ */ React2.createElement("h1", { className: "title-page" }, title), subtitle && /* @__PURE__ */ React2.createElement("div", { className: "body ng-muted" }, subtitle)), actions && /* @__PURE__ */ React2.createElement("div", { className: "ng-pagehead__actions" }, actions));
  }
  function SideNav({ items, active, footer }) {
    return /* @__PURE__ */ React2.createElement("nav", { className: "ng-nav nav", "aria-label": "Main" }, items.map((it) => /* @__PURE__ */ React2.createElement("a", { key: it.key, href: it.href, className: cx("ng-nav__item", it.key === active && "ng-nav__item--on"), "aria-current": it.key === active ? "page" : void 0 }, /* @__PURE__ */ React2.createElement(Icon, { name: it.icon }), it.label)), footer && /* @__PURE__ */ React2.createElement("div", { className: "ng-nav__footer meta" }, footer));
  }
  function AppShell({ handle, visibility = "Public feed", nav, homeHref = "#", children }) {
    return /* @__PURE__ */ React2.createElement("div", { className: "ng-shell" }, /* @__PURE__ */ React2.createElement("div", { className: "ng-shell__inner" }, /* @__PURE__ */ React2.createElement("header", { className: "ng-shell__header" }, /* @__PURE__ */ React2.createElement("a", { className: "ng-shell__home", href: homeHref }, /* @__PURE__ */ React2.createElement(Logo, null)), /* @__PURE__ */ React2.createElement("div", { className: "ng-shell__user table" }, /* @__PURE__ */ React2.createElement("span", { className: "ng-shell__vis" }, visibility), handle)), /* @__PURE__ */ React2.createElement("div", { className: "ng-shell__body" }, nav, /* @__PURE__ */ React2.createElement("main", { className: "ng-shell__main" }, children))));
  }

  // entry.ts
  var w = window;
  w.NewsGeister = Object.assign(w.NewsGeister || {}, src_exports);
})();
