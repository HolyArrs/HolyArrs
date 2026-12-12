<!-- Customize: a copy of the theme in use, changed live on the page. A side panel on wide screens and a bottom sheet at 60% height on phones, so the page above stays visible as the preview. It is not modal on purpose: the page is the preview. -->
<script lang="ts">
	import BrandMark from '#lib/ui/BrandMark.svelte';
	import { copyText } from '#lib/ui/clipboard.ts';
	import { loaderBoxStyle, loaderMarkPx, loaderMarkStyle } from '#lib/ui/loader-mark.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { plainMessage as message } from '#lib/core/settings.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import SegmentedControl from '#lib/ui/SegmentedControl.svelte';
	import ThemeMini from './ThemeMini.svelte';
	import BgOptions from './options/background/BgOptions.svelte';
	import EffectsOptions from './options/effects/EffectsOptions.svelte';
	import TextShapeOptions from './options/text-shape/TextShapeOptions.svelte';
	import Avatar from '#lib/ui/Avatar.svelte';
	import { ask } from '#lib/ui/ask.svelte.ts';
	import { untrack } from 'svelte';
	import { fileOK, fontState, LIMITS, mediaUrl, newBg, newLogo, newParts, putFile, type Custom } from './theme-custom.svelte.ts';
	import LogoOptions from './options/logo/V2b.svelte'; // MOCK (18732): Logo layout 2b (Luis's pick)
	import { AUTO_KEYS, AUTO_PARENT, assetUrl, autoColour, BUILT_IN, checkTheme, contrast, formatColour, parseColour, SCHEMA, type Mode, type ThemeFile, DESCRIPTION_MAX } from './theme-file.ts';
	import { themeModes, FONTS } from './theme-apply.ts';
	import { fishCount } from './particles-aquarium.ts';
	import { rainLevel } from './particles-citynight.ts';
	import { snowLevel } from './snow.ts';
	import { activeTheme, dropOwnTheme, keepOwnTheme, pickKey, previewTheme, setThemePick, switchTheme, theme } from './theme.svelte.ts';
	import { setOverride } from './theme-overrides.svelte.ts';

	// MOCK (18732): Save keeps the changes on the theme itself (your own theme on the server, any other as this theme's own changes on
	// this device, reset from the theme's menu). Save as new theme makes a separate copy. copy: start as a copy (Save makes a new theme).
	let { open = $bindable(false), copy = false, blurb = '', file: given, info, live = true, key: ovKeyGiven, mineId }: { open?: boolean; copy?: boolean; /** The description the theme window shows, for themes without their own. */ blurb?: string; /** MOCK (18732): the theme being customized (the switch to it may not have landed yet). */ file?: ThemeFile; /** MOCK (18732): what the info card in the close-up box shows. */ info?: EditInfo; /** MOCK (18732): the edited theme is the one in use (only then does the app around follow the edit). */ live?: boolean; /** Its overrides key. */ key?: string; /** Its own-theme id, when it is one of yours. */ mineId?: number } = $props();

	// Status colours are read as text too, so they get a badge like the text colours.
	const READ = new Set([...SCHEMA.mustRead, 'text-faint', 'ok', 'wait', 'fail', 'info']);
	let base = $state<ThemeFile>(activeTheme());
	let mine = $state(0);
	// MOCK (18732): name and description belong to the author; only your own themes (or a new copy) can change them.
	let naming = $state(false);
	type EditInfo = { name: string; author: string; avatar?: string; bare?: boolean; contact?: string; cats: string[]; builtin: boolean; customized: boolean; version: string; downloads?: number; owned: boolean; modes?: 'both' | 'dark' | 'light' };
	let copiedContact = $state(false);
	async function copyContact(c: string) { try { if (!(await copyText(c))) throw new Error('copy'); copiedContact = true; setTimeout(() => (copiedContact = false), 1500); } catch { toasts.push(c, 'ok'); } }
	// MOCK (18732): hovering a colour lights up where it is used in the live preview. Each element's look is read, the colour is swapped for a test value, read again, and put back before anything paints; whatever changed uses it.
	let spotNone = $state(false);
	// MOCK (18732): the spotlight editor (V2) with five magnifier styles to compare (?loupe=1..5, or the M pill).
	const ver: number = 2;
	let pw = $state(0), ph = $state(0), lw = $state(0), lh = $state(0), zw = $state(0), zh = $state(0);
	const MAGS = [1, 2, 3, 4, 5];
	let mag = $state(1);
	function setMag(n: number) {
		mag = n;
		try { localStorage.setItem('holyarrs.mock.editor-loupe', String(n)); const u = new URL(location.href); u.searchParams.set('loupe', String(n)); u.searchParams.delete('editor'); history.replaceState(history.state, '', u); } catch {}
	}
	$effect(() => {
		if (!open) return;
		untrack(() => {
			const q = Number(new URL(location.href).searchParams.get('loupe'));
			const saved = Number((typeof localStorage !== 'undefined' && localStorage.getItem('holyarrs.mock.editor-loupe')) || 1);
			mag = MAGS.includes(q) ? q : MAGS.includes(saved) ? saved : 1;
		});
	});
	type Rect = { x: number; y: number; w: number; h: number; label: string };
	let spots = $state<Rect[]>([]);
	let spotKey = $state('');
	const main = $derived(spots[0] ?? null);
	const PART: [RegExp, string][] = [[/tank|sky|backdrop/, 'Background'], [/\btone\b/, 'Status dot'], [/\bsec\b/, 'Section'], [/ui-seg/, 'Switch'], [/ui-btn|ui-ibtn/, 'Button'], [/\bgo\b/, 'Arrow'], [/\bdiv\b/, 'Divider'], [/\bshell\b/, 'Page'], [/\btile\b/, 'Tile'], [/ui-sbi/, 'Nav item'], [/\bcount\b/, 'Badge'], [/\bfind\b/, 'Search'], [/ui-topbar|\bbar\b/, 'Top bar'], [/amenu/, 'Alerts menu'], [/arow/, 'Alert row'], [/spill/, 'Status pill'], [/sdot|bdot/, 'Status dot'], [/alink/, 'Link'], [/atime/, 'Time'], [/afoot/, 'Divider'], [/\bbell\b/, 'Bell'], [/ui-sidebar/, 'Sidebar'], [/shelf/i, 'Row'], [/wide|card/i, 'Card'], [/\bpage\b/, 'Page'], [/pill/, 'Highlight'], [/\bic\b/, 'Icon'], [/label/, 'Label']];
	const partName = (e: Element): string => { const tag = e.closest('[data-part]')?.getAttribute('data-part'); if (tag) return tag; const c = typeof e.className === 'string' ? e.className : (e.getAttribute('class') ?? ''); for (const [re, n] of PART) if (re.test(c)) return n; if (/^H\d$/.test(e.tagName)) return 'Heading'; return e.parentElement && e.parentElement.tagName !== 'BODY' ? partName(e.parentElement) : 'Part'; };
	// Magnifier boxes: page drawn W wide inside a W x H box, at mag times the preview's own size, centred on f.
	function zoomAt(W: number, H: number, m: number, f: Rect | null): string {
		if (!f || !W || !pw) return 'none';
		const z = (m * pw) / W, s = W / 1280;
		return `translate(${W / 2 - (f.x + f.w / 2) * s * z}px, ${H / 2 - (f.y + f.h / 2) * s * z}px) scale(${z})`;
	}
	// The most a part can be magnified and still fit the box (between 1.2x and 3x).
	const fitMag = (W: number, H: number, f: Rect) => Math.max(1.2, Math.min(3, Math.min(W / ((f.w * pw) / 1280), H / ((f.h * pw) / 1280)) / 1.15));
	let pvEl = $state<HTMLElement>();
	let zoneEl = $state<HTMLElement>();
	const sx = (x: number) => (x * pw) / 1280;
	// Phone: smaller magnifiers so the controls keep room.
	const small = $derived(pw > 0 && pw < 420);
	const m1s = $derived(small ? 100 : 160), m2w = $derived(small ? 220 : 260), m2h = $derived(small ? 74 : 124);
	// Where the hovered colour shows, in the preview's own 1280 x 720 page, for the zoom, loupe and strip.
	let focus = $state<{ x: number; y: number; w: number; h: number } | null>(null);
	let focusLabel = $state('');
	const COLOUR_KEYS = SCHEMA.palette.filter((k) => !k.startsWith('logo-'));
	const one = (c: CSSStyleDeclaration) => c.color + c.backgroundColor + c.backgroundImage + c.borderTopColor + c.borderBottomColor + c.borderLeftColor + c.boxShadow + c.outlineColor + c.fill + c.stroke + c.textDecorationColor;
	const look = (e: Element) => one(getComputedStyle(e)) + one(getComputedStyle(e, '::before')) + one(getComputedStyle(e, '::after'));
	// Swap the colour (and the shades made from it) for a test value, see what changed, put it back before anything paints.
	function probe(root: HTMLElement, els: Element[], key: string): Element[] {
		root.classList.add('tmini-probe');
		const before = els.map(look);
		const own = SCHEMA.palette as readonly string[];
		const names = [...root.style].filter((n) => n === '--' + key || (n.startsWith('--' + key + '-') && !own.includes(n.slice(2))));
		const was = names.map((n) => root.style.getPropertyValue(n));
		const raw = root.style.getPropertyValue('--' + key).trim();
		names.forEach((n, i) => root.style.setProperty(n, n === '--' + key || !raw ? 'rgb(1, 254, 3)' : was[i].split(raw).join('rgb(1, 254, 3)')));
		const hit = els.filter((e, i) => look(e) !== before[i]);
		names.forEach((n, i) => root.style.setProperty(n, was[i]));
		getComputedStyle(root).color;
		root.classList.remove('tmini-probe');
		return hit;
	}
	// Only the outermost of a run of changed elements gets the ring, so text inside a lit button isn't ringed again.
	const outer = (hit: Element[], root: Element) => { const set = new Set(hit); return hit.filter((e) => e !== root && !(e.parentElement && set.has(e.parentElement) && e.parentElement !== root)); };
	const previewStage = () => panel?.querySelector<HTMLElement>('[data-testid=theme-editor-preview] .stage') ?? null;
	// Leaving a swatch clears the close-up a moment later, so moving to the next swatch pans the same close-up instead of fading it out and in.
	let spotTimer: ReturnType<typeof setTimeout> | undefined;
	let hoverKey = $state('');
	function spot(key: string) {
		clearTimeout(spotTimer);
		hoverKey = key;
		if (!key) { spotTimer = setTimeout(() => spotNow(''), 140); return; }
		spotNow(key);
	}
	// Only parts a person can see count: not hidden, not see-through, and inside the 1280 x 720 frame.
	const seen = (e: Element) => (e as HTMLElement).checkVisibility?.({ visibilityProperty: true, opacityProperty: true } as CheckVisibilityOptions) ?? true;
	// Where a colour reads best, when it is used in several places.
	const SPOT_LIKES: Record<string, RegExp> = { 'surface-1': /Tile|Card/, ok: /Status pill/, fail: /Status pill/, wait: /Status pill/, info: /Status pill/, text: /Heading|Tile|Card/ };
	function spotNow(key: string) {
		spotNone = false;
		focusLabel = key ? cname(key) : '';
		const stage = previewStage();
		if (!stage) return;
		stage.querySelectorAll('.tmini-hl').forEach((e) => e.classList.remove('tmini-hl'));
		stage.classList.toggle('tmini-dim', !!key);
		if (!key) { focus = null; spots = []; spotKey = ''; return; }
		const sr = stage.getBoundingClientRect(), k = sr.width / 1280;
		const inFrame = (e: Element) => { const r = e.getBoundingClientRect(); return r.right > sr.left + 1 && r.left < sr.right - 1 && r.bottom > sr.top + 1 && r.top < sr.bottom - 1; };
		const hit = probe(stage, [stage, ...stage.querySelectorAll<HTMLElement>('*')], key).filter((e) => e === stage || (seen(e) && inFrame(e)));
		spotNone = !hit.length;
		const lit = outer(hit, stage);
		lit.forEach((e) => e.classList.add('tmini-hl'));
		let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
		for (const e of lit) {
			const r = e.getBoundingClientRect();
			if (!r.width || !r.height) continue;
			x0 = Math.min(x0, (r.left - sr.left) / k); y0 = Math.min(y0, (r.top - sr.top) / k);
			x1 = Math.max(x1, (r.right - sr.left) / k); y1 = Math.max(y1, (r.bottom - sr.top) / k);
		}
		focus = x0 < x1 ? { x: Math.max(0, x0), y: Math.max(0, y0), w: Math.min(1280, x1) - Math.max(0, x0), h: Math.min(720, y1) - Math.max(0, y0) } : null;
		spotKey = key;
		const rs: (Rect & { a: number })[] = [];
		// Tiny parts (status dots, 1px lines) get a frame of at least 48 x 32 around them so the close-up still has something to show.
		const MINW = 48, MINH = 32;
		for (const e of hit) {
			if (e === stage) continue;
			const r = e.getBoundingClientRect();
			if (!r.width || !r.height) continue;
			let x = Math.max(0, (r.left - sr.left) / k), y = Math.max(0, (r.top - sr.top) / k);
			let w = Math.min(1280, (r.right - sr.left) / k) - x, h = Math.min(720, (r.bottom - sr.top) / k) - y;
			if (w <= 0 || h <= 0) continue;
			const a = w * h;
			if (w < MINW) { x = Math.max(0, x - (MINW - w) / 2); w = MINW; }
			if (h < MINH) { y = Math.max(0, y - (MINH - h) / 2); h = MINH; }
			rs.push({ x, y, w, h, a, label: partName(e) });
		}
		// The main spot: the biggest part that isn't the whole page (Page itself goes to the page); then up to two more of a different kind.
		rs.sort((p, q) => q.a - p.a);
		const wholePage = (r: Rect) => /^(Background|Snow|Particles|Page)/.test(r.label);
		const likes = SPOT_LIKES[key];
		const fits = rs.filter((r) => r.a < 1280 * 720 * 0.5 && !wholePage(r));
		const pref = key === 'bg' ? rs.filter(wholePage) : [...fits.filter((r) => likes?.test(r.label)), ...fits.filter((r) => !likes?.test(r.label))];
		const ordered = [...pref, ...rs.filter((r) => !pref.includes(r))];
		const kinds = new Set<string>(), pickd: Rect[] = [];
		for (const r of ordered) if (!kinds.has(r.label)) { kinds.add(r.label); pickd.push(r); }
		for (const r of ordered) if (pickd.length < 3 && !pickd.includes(r)) pickd.push(r);
		if (key === 'bg' && pickd[0]) pickd[0] = { ...pickd[0], x: 0, y: 0, w: 1280, h: 720, label: 'Page' };
		spots = pickd;
	}
	// MOCK (18732): three pages instead of one long scroll; the last one used comes back next time.
	const FONT_OPTS = $derived([{ value: 'geist', label: 'Geist' }, { value: 'anton', label: 'Anton' }, { value: 'chakra', label: 'Chakra Petch' }, { value: 'vt323', label: 'VT323' }, { value: 'serif', label: 'Serif' }, { value: 'system', label: t('accounts.theme.system') }]);
	const PAGES = [{ value: 'colours', label: 'Colours' }, { value: 'text', label: 'Text & shape' }, { value: 'effects', label: 'Effects' }, { value: 'background', label: 'Background' }, { value: 'logo', label: 'Logo' }];
	let page = $state(((p) => (PAGES.some((o) => o.value === p) ? p : 'colours'))((typeof localStorage !== 'undefined' && localStorage.getItem('holyarrs.mock.editor-page')) || 'colours'));
	$effect(() => { try { localStorage.setItem('holyarrs.mock.editor-page', page); } catch {} });
	const canName = $derived(!!mine || copy || naming);
	let draft = $state<ThemeFile>(copyOf(activeTheme(), 0));
	let editMode = $state<Mode>('light');
	let busy = $state(false);
	let panel = $state<HTMLElement | null>(null);
	// Widest swatch row (swatch, one-line name, badge), so the lists drop to fewer columns instead of wrapping a name.
	let colW = $state(0);
	let logoW = $state(0);
	$effect(() => {
		if (!open || !panel) return;
		void t('accounts.theme.c.page');
		const measure = () => {
			let w = 0, lw = 0;
			for (const li of panel!.querySelectorAll<HTMLElement>('.colours li')) {
				const name = li.querySelector<HTMLElement>('.cname'), badge = li.querySelector<HTMLElement>('.badge');
				const need = 36 + (name?.scrollWidth ?? 0) + (badge ? badge.offsetWidth + 8 : 0);
				if (li.closest('.logo-row')) lw = Math.max(lw, need);
				else w = Math.max(w, need);
			}
			colW = Math.ceil(w);
			logoW = Math.ceil(lw);
		};
		measure();
		document.fonts?.ready.then(measure);
	});

	const LOADER = ['logo-ring', 'logo-track'];
	const LOGO = SCHEMA.palette.filter((k) => k.startsWith('logo-') && !LOADER.includes(k));
	const modes = $derived(themeModes(draft));
	const logoVars = $derived(SCHEMA.palette.filter((k) => k.startsWith('logo-')).map((k) => `--${k}: ${draft[editMode]?.[k] ?? (BUILT_IN[0][editMode] as Record<string, string>)?.[k]}`).join(';'));
	// The small preview shows only the mode being edited; the page itself stays in the mode in use.
	const shownDraft = $derived.by(() => {
		const d = $state.snapshot(draft) as ThemeFile;
		return { ...d, light: editMode === 'light' ? d.light : undefined, dark: editMode === 'dark' ? d.dark : undefined };
	});
	const modeTabs = $derived(modes.map((m) => ({ value: m, label: t(m === 'light' ? 'accounts.theme.light' : 'accounts.theme.dark') })));

	// Opening takes a fresh copy of the theme in use; closing puts the picked theme back on the page.
	$effect(() => {
		if (!open) return;
		untrack(() => {
			base = given ?? activeTheme();
			mine = copy ? 0 : given ? (mineId ?? 0) : theme.mine;
			naming = false;
			// Changes to a theme you did not make keep its name and id: they belong to that theme.
			draft = copyOf(base, copy ? 0 : 1);
			editMode = draft[theme.value] ? theme.value : themeModes(draft)[0];
			initAuto();
		});
		// The dialog itself takes focus: nothing in the colour grid lights up until someone points at it or tabs to it.
		queueMicrotask(() => panel?.focus());
		return () => previewTheme(null);
	});
	$effect(() => {
		if (open && live) previewTheme($state.snapshot(draft) as ThemeFile);
	});

	function copyOf(f: ThemeFile, own: number): ThemeFile {
		const c = structuredClone($state.snapshot(f)) as ThemeFile;
		if (!own) {
			const slug = c.name.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '').slice(0, 28) || 'theme';
			c.id = `${slug}-${Math.random().toString(36).slice(2, 8)}`;
			c.name = `${c.name} 2`.slice(0, SCHEMA.nameMax);
			c.author = '';
		}
		return c;
	}

	// <input type=color> takes #rrggbb only; a see-through colour keeps its alpha.
	function hexOf(v: string): string {
		const c = parseColour(v);
		return c ? formatColour([c[0], c[1], c[2], 1]) : '#000000';
	}
	function setColour(key: string, hex: string) {
		const old = parseColour(draft[editMode]![key]);
		const c = parseColour(hex);
		if (!c) return;
		draft[editMode]![key] = formatColour([c[0], c[1], c[2], old?.[3] ?? 1]);
		if (autoOn[editMode]) autoOn[editMode][key] = false;
		followAuto(editMode);
	}

	/* MOCK (18732): the 17-colour plan. Groups, plus colours that follow a parent (Auto chip). */
	const GROUPS: { name: string; keys: string[] }[][] = [
		[{ name: 'Surfaces', keys: ['bg', 'surface-1', 'surface-2', 'surface-3', 'inverse', 'scrim'] }],
		[{ name: 'Lines', keys: ['line', 'line-strong'] }, { name: 'Text', keys: ['text', 'text-muted', 'text-faint'] }],
		[{ name: 'Accent', keys: ['accent', 'accent-text', 'on-accent'] }],
		[{ name: 'Status', keys: ['ok', 'wait', 'fail', 'info'] }]
	];
	const NEW_NAMES: Record<string, string> = { inverse: 'Inverse', 'on-accent': 'On accent', scrim: 'Shade' };
	const cname = (k: string) => NEW_NAMES[k] ?? t('accounts.theme.c.' + k);
	let autoOn = $state<Record<string, Record<string, boolean>>>({});
	let advOpen = $state(false);
	function palOf(m: Mode) {
		const p = draft[m] as Record<string, string>;
		return Object.fromEntries(SCHEMA.palette.map((k) => [k, parseColour(p?.[k] ?? (BUILT_IN[0][m] as Record<string, string>)?.[k])]));
	}
	const autoOf = (k: string, m: Mode) => formatColour(autoColour(k, palOf(m), m));
	function initAuto() {
		const out: Record<string, Record<string, boolean>> = {};
		for (const m of themeModes(draft)) {
			out[m] = {};
			const p = draft[m] as Record<string, string>;
			for (const k of AUTO_KEYS) {
				const v = p[k];
				out[m][k] = v === undefined || v.toLowerCase() === autoOf(k, m).toLowerCase();
			}
		}
		autoOn = out;
		for (const m of themeModes(draft)) followAuto(m);
	}
	/** Auto colours take their parent's new value; order matters (accent text and on accent read the accent and surfaces). */
	function followAuto(m: Mode) {
		const p = draft[m] as Record<string, string> | undefined;
		if (!p) return;
		for (const k of ['surface-3', 'line-strong', 'inverse', 'scrim', 'accent-text', 'on-accent']) if (autoOn[m]?.[k]) p[k] = autoOf(k, m);
	}
	function toAuto(k: string) {
		if (!autoOn[editMode]) autoOn[editMode] = {};
		autoOn[editMode][k] = true;
		followAuto(editMode);
	}

	/* MOCK (18732): Colours tab = strips + a small mock per place. */
	/** Swatch hover/focus: lights up and zooms the preview. Put on the outermost element of a swatch only. */
	const hv = (k: string) => ({ onpointerenter: () => spot(k), onpointerleave: () => spot(''), onfocusin: () => spot(k), onfocusout: () => spot('') });
	const PLACES = [
		{ name: 'Background & cards', keys: ['bg', 'surface-1', 'surface-2', 'surface-3', 'line', 'line-strong', 'scrim'] },
		{ name: 'Words', keys: ['text', 'text-muted', 'text-faint', 'inverse'] },
		{ name: 'Buttons & highlights', keys: ['accent', 'accent-text', 'on-accent'] },
		{ name: 'Alerts', keys: ['ok', 'wait', 'fail', 'info'] }
	];
	const colOf = (k: string) => draft[editMode]?.[k] ?? (BUILT_IN[0][editMode] as Record<string, string>)?.[k] ?? '#000000';
	const isLinked = (k: string) => AUTO_KEYS.includes(k) && !!autoOn[editMode]?.[k];
	const isOver = (k: string) => AUTO_KEYS.includes(k) && !autoOn[editMode]?.[k];
	/* MOCK (18732): own background, logo decoration, particles and fonts (theme "custom"; files in IndexedDB). */
	const cu = (): Custom => (draft.custom ??= {});
	let upErr = $state('');
	function pickFile(accept: string, multiple = false): Promise<File[]> {
		return new Promise((res) => {
			const i = document.createElement('input');
			i.type = 'file';
			i.accept = accept;
			i.multiple = multiple;
			i.onchange = () => res([...(i.files ?? [])]);
			i.click();
		});
	}
	async function store(f: File | undefined, kind: Parameters<typeof fileOK>[1]): Promise<string> {
		if (!f) return '';
		const e = fileOK(f, kind);
		upErr = e;
		if (e) return '';
		return putFile(f);
	}
	// Background, per mode (follows the Light/Dark switch).
	const bgm = $derived(draft.custom?.bg?.[editMode]);
	// The theme's own picture (built-ins and packs keep it under backdrop), shown as the picked Picture until one of your own replaces it.
	const themePic = $derived.by(() => { const b = draft.backdrop?.[editMode]; return typeof b?.image === 'string' ? assetUrl(base, b.image) : ''; });
	const bgView = $derived<typeof bgm>(bgm ?? (themePic ? { ...newBg(), type: 'picture', wash: Math.min(80, Number(draft.backdrop?.[editMode]?.wash ?? 40)) } : undefined));
	const bgUrl = $derived(bgm?.file ? mediaUrl(bgm.file) : bgView?.type === 'picture' ? themePic : '');
	function bgSet<K extends keyof ReturnType<typeof newBg>>(k: K, v: ReturnType<typeof newBg>[K]) {
		const c = cu();
		c.bg ??= {};
		c.bg[editMode] ??= bgView ? { ...bgView } : newBg();
		c.bg[editMode]![k] = v;
	}
	async function bgUpload(files: File[]) {
		const f = files[0];
		if (!f) return;
		const video = /\.(mp4|webm)$/i.test(f.name);
		const key = await store(f, video ? 'video' : 'image');
		if (!key) return;
		bgSet('file', key);
		bgSet('type', video ? 'video' : 'picture');
	}
	function bgDrop(e: DragEvent) {
		e.preventDefault();
		bgUpload([...(e.dataTransfer?.files ?? [])]);
	}
	const POS = ['0% 0%', '50% 0%', '100% 0%', '0% 50%', '50% 50%', '100% 50%', '0% 100%', '50% 100%', '100% 100%'];
	// Readability: Text against the picture's average colour under the wash.
	let avg = $state<[number, number, number] | null>(null);
	$effect(() => {
		const u = bgm && bgm.type !== 'none' ? mediaUrl(bgm.file) : '';
		avg = null;
		if (!u) return;
		const el = bgm!.type === 'video' ? Object.assign(document.createElement('video'), { muted: true, src: u, preload: 'auto' }) : Object.assign(new Image(), { src: u });
		const read = () => {
			try {
				const c = Object.assign(document.createElement('canvas'), { width: 8, height: 8 });
				const g = c.getContext('2d')!;
				g.drawImage(el as CanvasImageSource, 0, 0, 8, 8);
				const d = g.getImageData(0, 0, 8, 8).data;
				let r = 0, gg = 0, b = 0;
				for (let i = 0; i < d.length; i += 4) { r += d[i]; gg += d[i + 1]; b += d[i + 2]; }
				avg = [r / 64, gg / 64, b / 64];
			} catch { avg = null; }
		};
		if (el instanceof HTMLVideoElement) el.addEventListener('loadeddata', read, { once: true });
		else el.addEventListener('load', read, { once: true });
	});
	const readable = $derived.by(() => {
		if (!avg || !bgm) return 0;
		const pg = parseColour(draft[editMode]?.bg) ?? [0, 0, 0, 1];
		const tx = parseColour(draft[editMode]?.text) ?? [255, 255, 255, 1];
		const w = bgm.wash / 100;
		const mixed = [pg[0] * w + avg[0] * (1 - w), pg[1] * w + avg[1] * (1 - w), pg[2] * w + avg[2] * (1 - w), 1];
		return Math.round(contrast(tx, mixed) * 10) / 10;
	});
	function fixWash() {
		if (!bgm) return;
		let w = bgm.wash;
		const pg = parseColour(draft[editMode]?.bg) ?? [0, 0, 0, 1];
		const tx = parseColour(draft[editMode]?.text) ?? [255, 255, 255, 1];
		while (w < 80 && avg) {
			const k = w / 100;
			if (contrast(tx, [pg[0] * k + avg[0] * (1 - k), pg[1] * k + avg[1] * (1 - k), pg[2] * k + avg[2] * (1 - k), 1]) >= 4.5) break;
			w += 5;
		}
		bgSet('wash', Math.min(80, w));
	}
	// Logo decoration.
	const lg = $derived(draft.custom?.logo);
	const ownLogo = $derived(!!lg?.on);
	const logoChoice = $derived(ownLogo ? '__own' : draft.effects.logo);
	function setLogoChoice(v: string) {
		if (v === '__own') {
			const c = cu();
			c.logo ??= newLogo();
			c.logo.on = true;
			draft.effects.logo = 'none';
		} else {
			if (draft.custom?.logo) draft.custom.logo.on = false;
			draft.effects.logo = v;
		}
	}
	async function logoUpload() {
		const key = await store((await pickFile('.png,.webp,.svg,image/png,image/webp,image/svg+xml'))[0], 'logo');
		if (key) { const c = cu(); c.logo ??= newLogo(); c.logo.file = key; c.logo.on = true; draft.effects.logo = 'none'; }
	}
	function logoReset() {
		if (draft.custom) delete draft.custom.logo;
		draft.effects.logo = base.effects.logo;
	}
	const nudgeLogo = (dx: number, dy: number) => { if (lg) { lg.x = Math.max(-60, Math.min(120, lg.x + dx)); lg.y = Math.max(-60, Math.min(120, lg.y + dy)); } };
	const decoVars = $derived(lg?.on && mediaUrl(lg.file) ? `--logo-deco: url("${mediaUrl(lg.file)}"); --logo-deco-size: ${lg.size}%; --logo-deco-x: ${lg.x}%; --logo-deco-y: ${lg.y}%; --logo-deco-rot: ${lg.rot}deg;` : '--logo-deco: none;');
	// MOCK (18732): layout options for the Logo decoration block.
	const logoCtx = $derived({ lg, own: ownLogo, choice: logoChoice, choices: [{ value: 'none', label: t('accounts.theme.none') }, { value: 'santa-hat', label: t('accounts.theme.logoSantaHat') }, { value: '__own', label: 'Your own' }], setChoice: setLogoChoice, upload: logoUpload, reset: logoReset, drop: logoDrop, drag: logoDrag, key: logoKey, patch: (p: Partial<NonNullable<typeof lg>>) => { if (lg) Object.assign(lg, p); }, url: lg?.file ? mediaUrl(lg.file) : undefined, vars: `${logoVars};${decoVars}`, mode: editMode, mark: draft.effects.logo, title: t('accounts.theme.logoDecor') });
	function logoKey(e: KeyboardEvent) {
		const d = e.shiftKey ? 10 : 2;
		const m: Record<string, [number, number]> = { ArrowLeft: [-d, 0], ArrowRight: [d, 0], ArrowUp: [0, -d], ArrowDown: [0, d] };
		if (m[e.key]) { e.preventDefault(); nudgeLogo(...m[e.key]); }
	}
	function logoDrop(e: DragEvent) {
		e.preventDefault();
		const f = e.dataTransfer?.files?.[0];
		if (f) store(f, 'logo').then((key) => { if (key) { const c = cu(); c.logo ??= newLogo(); c.logo.file = key; c.logo.on = true; draft.effects.logo = 'none'; } });
	}
	let dragging = false;
	function logoDrag(e: PointerEvent) {
		if (!lg?.on) return;
		const box = (e.currentTarget as HTMLElement).getBoundingClientRect();
		const move = (ev: PointerEvent) => {
			const s = lg.size / 100;
			lg.x = Math.round(((ev.clientX - box.left) / box.width) * 100 - (s * 100) / 2);
			lg.y = Math.round(((ev.clientY - box.top) / box.height) * 100 - (s * 100) / 2);
		};
		dragging = true;
		(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
		move(e);
		const el = e.currentTarget as HTMLElement;
		const up = () => { dragging = false; el.removeEventListener('pointermove', move); el.removeEventListener('pointerup', up); };
		el.addEventListener('pointermove', move);
		el.addEventListener('pointerup', up);
	}
	// Particles.
	const pt = $derived(draft.custom?.particles);
	const ownParts = $derived(!!pt?.on);
	function setParticles(v: string) {
		if (v === '__own') {
			const c = cu();
			c.particles ??= newParts();
			c.particles.on = true;
			draft.effects.particles = 'none';
		} else {
			if (draft.custom?.particles) draft.custom.particles.on = false;
			draft.effects.particles = v;
		}
	}
	async function spriteUpload() {
		const files = (await pickFile('.png,.webp,.svg,image/png,image/webp,image/svg+xml', true)).slice(0, 3);
		const keys: string[] = [];
		for (const f of files) { const k = await store(f, 'sprite'); if (k) keys.push(k); }
		if (keys.length && pt) pt.files = [...pt.files, ...keys].slice(-3);
	}
	// Fonts: only on themes you own or a new copy.
	async function fontUpload(slot: 'display' | 'ui') {
		const f = (await pickFile('.woff2,.woff,.ttf,.otf'))[0];
		const key = await store(f, 'font');
		if (!key || !f) return;
		const c = cu();
		c.fonts ??= {};
		c.fonts[slot] = { file: key, name: f.name.replace(/\.[^.]+$/, '') };
	}
	function ftKey(e: KeyboardEvent, slot: 'display' | 'ui', opts: { value: string }[], i: number) {
		const d = e.key === 'ArrowRight' || e.key === 'ArrowDown' ? 1 : e.key === 'ArrowLeft' || e.key === 'ArrowUp' ? -1 : 0;
		const j = e.key === 'Home' ? 0 : e.key === 'End' ? opts.length - 1 : d ? (i + d + opts.length) % opts.length : -1;
		if (j < 0) return;
		e.preventDefault();
		(e.currentTarget as HTMLElement).parentElement?.querySelectorAll<HTMLButtonElement>('.ftile')[j]?.focus();
		// Arrows pick the font straight away; "Your own" opens the file picker only on Enter, Space or a click.
		if (opts[j].value !== '__own') setFont(slot, opts[j].value);
	}
	const fontVal = (slot: 'display' | 'ui') => (draft.custom?.fonts?.[slot] ? '__own' : slot === 'display' ? draft.type.display : draft.type.ui);
	function setFont(slot: 'display' | 'ui', v: string) {
		if (v === '__own') { if (!draft.custom?.fonts?.[slot]) fontUpload(slot); return; }
		if (draft.custom?.fonts) delete draft.custom.fonts[slot];
		if (slot === 'display') draft.type.display = v; else draft.type.ui = v;
	}
	function ratio(key: string): number {
		const p = draft[editMode]!;
		const fg = parseColour(p[key]), bg = parseColour(p.bg);
		return fg && bg ? Math.round(contrast(fg, bg) * 10) / 10 : 0;
	}

	function reset() {
		draft = copyOf(base, mine);
	}
	async function save(asNew = false) {
		if (asNew && !canName) {
			naming = true;
			draft.name = `${draft.name} 2`.slice(0, SCHEMA.nameMax);
			draft.description = '';
			queueMicrotask(() => panel?.querySelector<HTMLInputElement>('[data-testid=theme-editor-name]')?.select());
			return;
		}
		if (naming) asNew = true;
		const snap = $state.snapshot(draft) as ThemeFile;
		// Auto colours are left out so they keep following their parent colour.
		for (const m of ['light', 'dark'] as Mode[]) if (snap[m]) for (const k of AUTO_KEYS) if (autoOn[m]?.[k]) delete (snap[m] as Record<string, string>)[k];
		const c = checkTheme(asNew ? (naming ? { ...copyOf(snap, 0), name: snap.name, description: snap.description } : copyOf(snap, 0)) : snap);
		if (!c.ok) {
			toasts.push(t('accounts.theme.couldntSave'), 'fail', { body: c.error });
			return;
		}
		if (!asNew && !mine && !copy) {
			setOverride(ovKeyGiven ?? pickKey(theme), c.theme);
			if (live) {
				previewTheme(null);
				setThemePick({});
			}
			toasts.push(`Changes saved to ${c.theme.name}`, 'ok', { body: 'Reset to original from the theme\'s menu puts it back.' });
			open = false;
			return;
		}
		busy = true;
		try {
			const r = await keepOwnTheme(c.theme, asNew ? 0 : mine);
			// MOCK (18732): the server keeps no own media; this browser keeps it with the theme as an override.
			if (c.theme.custom) { r.theme.custom = c.theme.custom; setOverride(asNew ? `mine:${r.id}` : (ovKeyGiven ?? pickKey(theme)), r.theme); }
			if (live) {
				previewTheme(null);
				switchTheme({ id: r.theme.id, mine: r.id, file: r.theme });
			}
			toasts.push(t('accounts.theme.saved', { name: r.theme.name }), 'ok', { body: c.nudged.length ? t('accounts.theme.nudged') : undefined });
			open = false;
		} catch (e) {
			toasts.push(t('accounts.theme.couldntSave'), 'fail', { body: message(e) });
		} finally {
			busy = false;
		}
	}
	async function remove() {
		if (!mine || !(await ask(t('accounts.theme.deleteAsk', { name: base.name }), { yes: t('accounts.theme.delete'), danger: true }))) return;
		busy = true;
		try {
			await dropOwnTheme(mine);
			toasts.push(t('accounts.theme.deleted'), 'ok');
			open = false;
		} catch (e) {
			toasts.push(t('accounts.theme.couldntSave'), 'fail', { body: message(e) });
		} finally {
			busy = false;
		}
	}
	// The panel lives on <body> so a page's own layers (the sticky top bar) can never sit over its header.
	function toBody(node: HTMLElement) {
		document.body.appendChild(node);
		return { destroy: () => node.remove() };
	}
	function keys(e: KeyboardEvent) {
		if (e.key === 'Escape') {
			e.stopPropagation();
			open = false;
		}
	}
</script>

{#snippet crow(key: string)}
	{@const cv = draft[editMode]?.[key] ?? (BUILT_IN[0][editMode] as Record<string, string>)?.[key] ?? '#000000'}
	<li onmouseenter={() => spot(key)} onmouseleave={() => spot('')}>
		<label class="col">
			<input type="color" value={hexOf(cv)} oninput={(e) => setColour(key, e.currentTarget.value)} />
			<span class="cname">{t('accounts.theme.c.' + key)}</span>
		</label>
		{@render sample(key, cv)}
	</li>
{/snippet}

{#snippet ftiles(slot: 'display' | 'ui', label: string, opts: { value: string; label: string }[])}
	{@const cur = fontVal(slot)}
	<div class="line">
		<span id="th-ft-{slot}">{label}</span>
		<div class="ftiles" role="radiogroup" aria-labelledby="th-ft-{slot}" data-testid="theme-editor-font-{slot}">
			{#each opts as o, i (o.value)}
				{@const on = o.value === cur}
				<button type="button" class="ftile" role="radio" aria-checked={on} tabindex={on || (!opts.some((x) => x.value === cur) && i === 0) ? 0 : -1} title={o.label} onclick={() => setFont(slot, o.value)} onkeydown={(e) => ftKey(e, slot, opts, i)}>
					{#if o.value === '__own'}
						<span class="ft-aa ft-ico" aria-hidden="true"><Icon name={draft.custom?.fonts?.[slot] ? 'upload' : 'plus'} size={18} /></span>
					{:else}
						<span class="ft-aa" aria-hidden="true" style:font-family={FONTS[o.value] ?? 'inherit'}>Aa</span>
					{/if}
					<span class="ft-n">{o.label}</span>
				</button>
			{/each}
		</div>
	</div>
{/snippet}
{#snippet crowx(key: string)}
	{@const r = READ.has(key) || key === 'accent-text' ? ratio(key) : 0}
	{@const cv = draft[editMode]?.[key] ?? (BUILT_IN[0][editMode] as Record<string, string>)?.[key] ?? '#000000'}
	{@const isAuto = !!autoOn[editMode]?.[key]}
	<li class="crow" onmouseleave={() => spot('')} onpointerenter={() => spot(key)} onfocusin={(e) => (e.target as HTMLElement).matches(':focus-visible') && spot(key)} onfocusout={() => spot('')} ontouchstart={() => spot(key)}>
		<label class="col">
			<input type="color" value={hexOf(cv)} oninput={(e) => setColour(key, e.currentTarget.value)} data-testid="theme-editor-{key}" />
			<span class="cname">{cname(key)}</span>
		</label>
		{@render sample(key, cv)}
		{#if r}<span class="badge" class:low={r < SCHEMA.minContrast} title={r < SCHEMA.minContrast ? t('accounts.theme.contrastLow') : t('accounts.theme.contrastOk')}>{r}:1</span>{:else}<span class="badge none" aria-hidden="true">–</span>{/if}
		{#if AUTO_KEYS.includes(key)}<button type="button" class="auto" class:on={isAuto} aria-pressed={isAuto} title={isAuto ? `Follows ${cname(AUTO_PARENT[key])}` : `Back to Auto (follows ${cname(AUTO_PARENT[key])})`} onclick={() => toAuto(key)} data-testid="theme-editor-auto-{key}">Auto</button>{:else}<span class="auto-slot" aria-hidden="true"></span>{/if}
	</li>
{/snippet}

{#snippet linkico()}<svg class="lico" viewBox="0 0 24 24" width="12" height="12" aria-hidden="true"><path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"/></svg>{/snippet}
{#snippet stripsw(key: string)}
	{@const cv = colOf(key)}
	<label class="ssw" title="{cname(key)} · {hexOf(cv)}{isLinked(key) ? ` · linked to ${cname(AUTO_PARENT[key])}` : ''}" {...hv(key)}>
		<span class="sfill" style:background={cv}><input type="color" value={hexOf(cv)} oninput={(e) => setColour(key, e.currentTarget.value)} aria-label={cname(key)} />{#if isLinked(key)}<span class="slink">{@render linkico()}</span>{/if}</span>
		<span class="sname">{cname(key)}</span>
	</label>
{/snippet}
<!-- The small mock: one glance per place. -->
{#snippet pmock(pi: number)}
	<div class="pmock" aria-hidden="true" style:background={colOf('bg')}>
		{#if pi === 0}<i class="pm-card" style:background={colOf('surface-1')} style:box-shadow="0 0 0 1px {colOf('line')}, 0 4px 10px {colOf('scrim')}"><i style:background={colOf('surface-2')}></i></i>
		{:else if pi === 1}<span class="pm-txt"><b style:color={colOf('text')}>Dune</b><small style:color={colOf('text-muted')}>2021 · Film</small><small style:color={colOf('text-faint')}>Added 2 days ago</small></span>
		{:else if pi === 2}<span class="pm-btns"><i class="pm-btn" style:background={colOf('accent')} style:color={colOf('on-accent')}>Request</i><b style:color={colOf('accent-text')}>Details</b></span>
		{:else}<span class="pm-alerts">{#each ['ok', 'wait', 'fail', 'info'] as s (s)}<i style:background="color-mix(in srgb, {colOf(s)} 22%, {colOf('surface-1')})"><i style:background={colOf(s)}></i></i>{/each}</span>{/if}
	</div>
{/snippet}

{#snippet sample(key: string, c: string)}
	{@const pg = draft[editMode]?.bg ?? '#000'}
	{@const card = draft[editMode]?.['surface-1'] ?? pg}
	{@const ln = draft[editMode]?.line ?? 'transparent'}
	{@const ac = draft[editMode]?.accent ?? '#888'}
	<!-- One box size for every kind; what is inside shows the real use. -->
	<span class="smp" aria-hidden="true" style:background={['bg', 'surface-1', 'surface-2', 'surface-3', 'inverse'].includes(key) ? c : key.startsWith('line') ? card : pg} style:box-shadow={key.startsWith('line') ? `inset 0 0 0 1.5px ${c}` : `inset 0 0 0 1px ${ln}`}>
		{#if key === 'text' || key === 'text-muted' || key === 'text-faint' || key === 'accent-text'}<b style:color={c}>Aa</b>
		{:else if key === 'accent'}<i class="s-btn" style:background={c}></i>
		{:else if key === 'on-accent'}<i class="s-btn" style:background={ac}><b style:color={c}>Aa</b></i>
		{:else if key === 'ok' || key === 'wait' || key === 'fail' || key === 'info'}<i class="s-pill" style:background="color-mix(in srgb, {c} 22%, {card})"><i style:background={c}></i></i>
		{:else if key === 'scrim'}<i class="s-card" style:background={card} style:box-shadow="0 2px 5px {c}"></i>{/if}
	</span>
{/snippet}

{#if open}
	<div class="ed-dim" use:toBody aria-hidden="true" onclick={() => (open = false)}></div>
	<div class="editor v{ver}" role="dialog" tabindex="-1" aria-modal="true" aria-labelledby="th-ed-t" bind:this={panel} use:toBody onkeydown={keys} data-testid="theme-editor">
		<header class="thead">
			<h2 id="th-ed-t">Customize theme</h2>
			<IconButton icon="x" size="sm" label={t('accounts.theme.close')} onclick={() => (open = false)} />
		</header>
		<div class="hd2">
		<details class="pv" open><summary>Preview</summary>
			<div class="preview" data-testid="theme-editor-preview" data-mode={editMode} bind:clientWidth={pw} bind:clientHeight={ph} bind:this={pvEl}>
				<ThemeMini k="editor-draft" file={shownDraft} mode={editMode} label="Live preview" alerts />
				{#if spotNone}<span class="spotnone">Not used on this page</span>{/if}
			</div>
		</details>
		<!-- MOCK (18732): the docked close-up (M3): fits the hovered part, up to 3x, and fades between parts. -->
		<div class="zbox" data-testid="editor-mag">
			<div class="zinfo" class:away={!!main} data-testid="editor-info">
				{#if canName}<input class="zi-name zi-in" type="text" autocomplete="off" aria-label={t('accounts.theme.name')} placeholder="Theme name" maxlength={SCHEMA.nameMax} bind:value={draft.name} data-testid="theme-editor-name" />{:else}<h3 class="zi-name" dir="auto">{info?.name ?? draft.name}</h3>{/if}
				{#if info}
					<div class="zi-row">
					<div class="zi-by small"><Avatar name={info.author} src={info.avatar} bare={info.bare} size={20} /><span dir="auto">{info.author}</span>
						{#if info.contact}{#if info.contact.startsWith('https://')}<a class="zi-ct" href={info.contact} target="_blank" rel="noopener noreferrer">Contact</a>{:else}<button type="button" class="zi-ct" title={info.contact} onclick={() => copyContact(info.contact ?? '')}>{copiedContact ? 'Copied' : 'Contact'}</button>{/if}{/if}
					</div>
					<div class="zi-tags">{#each info.cats as c (c)}<span class="zi-tag">{c}</span>{/each}{#if info.builtin}<span class="zi-tag b">Built in</span>{/if}{#if info.customized}<span class="zi-tag cz">Customized</span>{/if}{#if info.modes}{@const tip = { both: 'Light and dark', dark: 'Dark only', light: 'Light only' }[info.modes]}<span class="zi-tag zi-mode" title={tip} aria-label={tip} role="img" data-testid="editor-mode-{info.modes}">{#if info.modes !== 'dark'}<Icon name="sun" size={12} />{/if}{#if info.modes !== 'light'}<Icon name="moon" size={12} />{/if}</span>{/if}</div>
					<div class="zi-meta xs"><span class="mono">Version {info.version}</span>{#if info.downloads != null}<span>{info.downloads.toLocaleString()} downloads</span>{/if}</div>
					</div>
				{/if}
				{#if canName}<textarea class="zi-in zi-ta" rows="2" maxlength={DESCRIPTION_MAX} aria-label="Description" placeholder="What this theme looks like, in a sentence or two" bind:value={draft.description} data-testid="theme-editor-about"></textarea><small class="zi-count">{(draft.description ?? '').length} / {DESCRIPTION_MAX}</small>{:else if draft.description || blurb}<p class="zi-desc small" dir="auto">{draft.description || blurb}</p>{/if}
				{#if !canName}<p class="zi-note xs">Name and description come from the author.</p>{/if}
				<p class="zi-hint xs">Hover a colour to zoom in</p>
			</div>
			{#if main}
					<div class="m-fade">
						<div class="zhead"><i style:background={draft[editMode]?.[spotKey] ?? '#000'}></i><b>{focusLabel}</b><span class="mono">{hexOf(draft[editMode]?.[spotKey] ?? '#000000')}</span><span class="zpart">{main.label}</span></div>
						<div class="zview" bind:clientWidth={zw} bind:clientHeight={zh}><div class="zoomer" style:width="{zw}px" style:transform={zoomAt(zw, zh, fitMag(zw, zh, main), main)}><ThemeMini k="editor-zoom" file={shownDraft} mode={editMode} label="" alerts /></div></div>
					</div>
			{/if}
		</div>
		</div>
		<div class="tabs"><span class="pgs"><SegmentedControl label="Editor pages" options={PAGES} bind:value={page} size="sm" /></span>{#if modes.length > 1}<span class="mode"><SegmentedControl label="Mode" options={modeTabs} bind:value={editMode} size="sm" /></span>{/if}</div>
		<div class="scroll pg-{page}" style:--colw="{colW || 150}px" style:--logow="{logoW || 110}px">
			{#if page === 'colours'}
			<section aria-labelledby="th-ed-c">
				<h3 id="th-ed-c">{t('accounts.theme.colours')}</h3>
						<div class="cva">
							{#each PLACES as pl, pi (pl.name)}
								{@const hk = pl.keys.includes(hoverKey) ? hoverKey : ''}
								<div class="place">
									{@render pmock(pi)}
									<div class="pbody"><div class="phd"><span class="gname">{pl.name}</span><span class="pcap" class:on={!!hk}>{#if hk}{cname(hk)} <span class="mono">{hexOf(colOf(hk))}</span>{:else}{pl.keys.length} colours{/if}</span></div>
										<div class="strip sm">{#each pl.keys as key (key)}{@render stripsw(key)}{/each}</div>
									</div>
								</div>
							{/each}
						</div>
					{#if false}
				<div class="cgrid">
					{#each GROUPS as col, ci (ci)}
						<div class="ccol">
							{#each col as g (g.name)}
								<div class="cgrp" class:adv={g.name === 'Advanced'}>
									<span class="gname">{g.name}</span>
									{#if true}
									<ul class="colours">
										{#each g.keys as key (key)}
											{@render crowx(key)}
										{/each}
									</ul>
									{/if}
								</div>
							{/each}
						</div>
					{/each}
				</div>
				{/if}

			</section>
			{:else if page === 'text'}
			<!-- MOCK (18732): Text & shape layout options live in options/text-shape/. -->
			{#snippet tsFont()}
				{@render ftiles('display', t('accounts.theme.font'), [...FONT_OPTS, { value: '__own', label: 'Your own' }])}
				{@render ftiles('ui', 'Body text font', [{ value: 'geist', label: 'Theme font' }, { value: 'system', label: 'System' }, { value: '__own', label: 'Your own' }])}
				{#if draft.custom?.fonts?.display || draft.custom?.fonts?.ui}
					<div class="ownfonts">
						{#each (['display', 'ui'] as const) as slot (slot)}
							{@const fo = draft.custom?.fonts?.[slot]}
							{#if fo}
								{@const st = fontState(fo.file)}
								<div class="ofont" data-testid="theme-editor-own-font-{slot}">
									<span class="ofs" style:font-family={st === 'ok' ? `'own-${fo.file.slice(4)}', inherit` : 'inherit'}>Aa Good evening, Alex</span>
									<span class="ofn">{slot === 'display' ? 'Title' : 'Body'}: {fo.name}{st === 'fail' ? ' · could not load, theme font used' : ''}</span>
									<button type="button" class="lnk" onclick={() => fontUpload(slot)}>Replace</button>
								</div>
							{/if}
						{/each}
						<label class="chk"><input type="checkbox" checked={!!draft.custom?.fonts?.ok} onchange={(e) => { const c = cu(); c.fonts ??= {}; c.fonts.ok = e.currentTarget.checked; }} data-testid="theme-editor-font-licence" /> I have the right to use this font</label>
					</div>
				{/if}
				<label class="switch"><input type="checkbox" bind:checked={draft.type.uppercase} /><span class="sw" aria-hidden="true"></span><span>{t('accounts.theme.uppercase')}</span></label>
			{/snippet}
			{#snippet tsRadius()}
				<label class="line range">
					<span>{t('accounts.theme.radius')}</span>
					<input type="range" min={SCHEMA.shape.radius[0]} max={SCHEMA.shape.radius[1]} step="1" bind:value={draft.shape.radius} data-testid="theme-editor-radius" />
					<output>{draft.shape.radius}px</output>
				</label>
			{/snippet}
			{#snippet tsShadow()}
				<div class="line shg">
					<span>{t('accounts.theme.shadow')}</span>
					<SegmentedControl label={t('accounts.theme.shadow')} size="sm" options={[{ value: 'soft', label: t('accounts.theme.shadowSoft') }, { value: 'none', label: t('accounts.theme.none') }, { value: 'hard', label: t('accounts.theme.shadowHard') }]} bind:value={draft.shape.shadow} />
				</div>
			{/snippet}
			{#snippet tsControls()}
				<div class="line">
					<span>{t('accounts.theme.controls')}</span>
					<SegmentedControl label={t('accounts.theme.controls')} size="sm" options={[{ value: 'modern', label: t('accounts.theme.controlsModern') }, { value: 'square', label: t('accounts.theme.controlsSquare') }, { value: 'classic', label: t('accounts.theme.controlsClassic') }]} bind:value={draft.shape.controls} />
				</div>
			{/snippet}
			{#snippet tsEdges()}
				<div class="sws">
					<label class="switch"><input type="checkbox" checked={draft.shape.border > 1} onchange={(e) => (draft.shape.border = e.currentTarget.checked ? 2 : 1)} /><span class="sw" aria-hidden="true"></span><span>{t('accounts.theme.thickEdges')}</span></label>
					<label class="switch" title="Accent halo on cards and buttons"><input type="checkbox" bind:checked={draft.effects.glow} data-testid="theme-editor-glow" /><span class="sw" aria-hidden="true"></span><span>{t('accounts.theme.glow')}</span></label>
					<label class="switch" title="Frosted see-through cards"><input type="checkbox" bind:checked={draft.effects.glass} data-testid="theme-editor-glass" /><span class="sw" aria-hidden="true"></span><span>{t('accounts.theme.glass')}</span></label>
				</div>
			{/snippet}
			<TextShapeOptions bind:draft {canName} bgUrl={bgUrl} bgType={bgm?.type ?? ''} bgColour={draft[editMode]?.bg ?? ''} fontOpts={FONT_OPTS} {upErr} onSaveNew={() => save(true)} fontEdit={tsFont} radius={tsRadius} shadow={tsShadow} controls={tsControls} edges={tsEdges} file={shownDraft} mode={editMode} />
			{:else if page === 'effects'}
			<section class="fx" aria-label="Effects" style="grid-column: 1 / -1"><EffectsOptions {draft} mode={editMode === 'light' ? 'light' : 'dark'} {ownParts} {setParticles} {spriteUpload} {upErr} amountText={() => `${ownParts ? `${Math.min(150, Math.round(draft.effects.amount * 1.5))}` : draft.effects.particles === 'aquarium' ? t('accounts.theme.fishCount', { n: fishCount(draft.effects.amount / 50) }) : draft.effects.particles === 'snow' ? t('accounts.theme.snow.' + snowLevel(draft.effects.amount)) : draft.effects.particles === 'neon' ? t('accounts.theme.rain.' + rainLevel(draft.effects.amount / 50)) : draft.effects.amount}`} /></section>
			{:else if page === 'background'}
			<!-- MOCK (18732): Background = Stage, layout 2d (Luis's pick). -->
			{#snippet bgBehind()}
				<SegmentedControl label={t('accounts.theme.pattern')} size="sm" options={[{ value: 'none', label: t('accounts.theme.none') }, { value: 'grid', label: t('accounts.theme.patternGrid') }, { value: 'dots', label: t('accounts.theme.patternDots') }]} bind:value={draft.effects.pattern} />
			{/snippet}
			<section class="bgx" aria-labelledby="th-ed-bgx">
				<h3 id="th-ed-bgx" class="bgx-h">Background</h3>
				<BgOptions own={!!bgm?.file} bgm={bgView} url={bgUrl} colour={draft[editMode]?.bg ?? ''} modeName={editMode === 'dark' ? 'dark' : 'light'} limitText={bgm?.type === 'video' ? `MP4 or WebM, short, up to ${LIMITS.video / 1048576} MB` : `JPG, PNG, WebP or AVIF, up to ${LIMITS.image / 1048576} MB`} {readable} {upErr} set={(k, val) => bgSet(k, val as never)} pick={async () => bgUpload(await pickFile(bgm?.type === 'video' ? '.mp4,.webm' : '.jpg,.jpeg,.png,.webp,.avif'))} drop={bgDrop} remove={() => bgSet('file', undefined)} {fixWash} behind={bgBehind} pattern={draft.effects.pattern ?? 'none'} />
			</section>
			{:else}
			<section aria-labelledby="th-ed-ld2">
				<div class="ldk-hd"><h3 id="th-ed-ld2">{t('accounts.theme.logoDecor')}</h3>{#if ownLogo && lg}<button type="button" class="ghost" onclick={logoReset}>Back to the theme's own</button>{/if}</div>
				<LogoOptions c={logoCtx} />
				{#if upErr}<p class="uperr" role="alert">{upErr}</p>{/if}
			</section>
			<section class="lgs">
				<div class="lpair">
				<div class="lcard">
				<h3 id="th-ed-l" class="lname">{t('accounts.theme.logo')}</h3>
				<div class="logo-row">
					<div class="logo-prev" class:drag={ownLogo} data-theme={editMode} style="{logoVars};{decoVars}" onpointerdown={logoDrag} data-testid="theme-editor-logo-preview" title={ownLogo ? 'Drag to place the decoration' : undefined}><BrandMark size={44} logo={draft.effects.logo} at="always" /></div>
					<ul class="colours" aria-labelledby="th-ed-l">
						{#each LOGO as key (key)}
							<li>
								<label class="col">
									<input type="color" value={hexOf(draft[editMode]?.[key] ?? (BUILT_IN[0][editMode] as Record<string, string>)?.[key] ?? '#000000')} oninput={(e) => setColour(key, e.currentTarget.value)} data-testid="theme-editor-{key}" />
									<span class="cname">{t('accounts.theme.c.' + key)}</span>
								</label>
							</li>
						{/each}
					</ul>
				</div>
				</div>
				<div class="lcard">
				<h3 id="th-ed-ld" class="lname">{t('accounts.theme.loading')}</h3>
				<div class="logo-row">
					<div class="logo-prev" data-theme={editMode} style="{logoVars};{decoVars}" data-testid="theme-editor-loading-preview">
						<div class="ld" style={loaderBoxStyle} aria-hidden="true">
							<svg viewBox="0 0 100 100"><circle cx="50" cy="50" r="46" fill="none" stroke="var(--logo-track)" stroke-width="1.6" /></svg>
							<span class="ld-mark" style={loaderMarkStyle}><BrandMark size={loaderMarkPx} logo={draft.effects.logo} at="always" /></span>
							<svg class="ld-ring" viewBox="0 0 100 100"><circle cx="50" cy="50" r="46" fill="none" stroke="var(--logo-ring)" stroke-width="1.8" stroke-linecap="round" stroke-dasharray="60 229" /></svg>
						</div>
					</div>
					<ul class="colours" aria-labelledby="th-ed-ld">
						{#each LOADER as key (key)}
							<li>
								<label class="col">
									<input type="color" value={hexOf(draft[editMode]?.[key] ?? (BUILT_IN[0][editMode] as Record<string, string>)?.[key] ?? '#000000')} oninput={(e) => setColour(key, e.currentTarget.value)} data-testid="theme-editor-{key}" />
									<span class="cname">{t('accounts.theme.c.' + key)}</span>
								</label>
							</li>
						{/each}
					</ul>
				</div>
				</div>
				</div>
			</section>
			{/if}
		</div>
		<footer>
			{#if mine}<Button variant="destructive" disabled={busy} onclick={remove}>{t('accounts.theme.delete')}</Button>{/if}
			<Button variant="secondary" disabled={busy} onclick={reset}>{t('accounts.theme.reset')}</Button>
			{#if !copy && !naming}<Button variant="secondary" disabled={busy} onclick={() => save(true)} data-testid="theme-editor-save-new">Save as new theme</Button>{/if}
			<Button variant="primary" {busy} disabled={busy || (naming && !draft.name.trim())} onclick={() => save()} data-testid="theme-editor-save">{copy || naming ? 'Save as new theme' : 'Save changes'}</Button>
		</footer>
	</div>
{/if}

<style>
	.about textarea { width: 100%; box-sizing: border-box; resize: vertical; min-height: 64px; padding: 8px 10px; border: 0; border-radius: var(--r-control, 10px); background: var(--surface-2); box-shadow: inset 0 0 0 1px var(--line); color: var(--text); font: inherit; }
	.about .count { margin-inline-start: 6px; color: var(--text-muted); font-weight: 400; font-variant-numeric: tabular-nums; }
	.about .count.full { color: var(--wait-text, var(--wait)); }
	/* One rhythm for the whole panel: 16px inset, 16px section padding, 28px swatches, 36px rows. */
	/* MOCK (18732): a centred card over a dimmed page; the body scrolls, the footer stays put. */
	.ed-dim { position: fixed; inset: 0; z-index: 59; background: rgb(0 0 0 / 0.5); }
	.editor { position: fixed; z-index: 60; inset: 0; margin: auto; display: flex; flex-direction: column; width: min(960px, calc(100vw - 32px)); height: min(860px, calc(100dvh - 48px)); overflow: hidden; border-radius: var(--r-modal, var(--r-panel)); background: var(--surface-1); box-shadow: var(--shadow-modal), 0 0 0 1px var(--line); color: var(--text); --row: 36px; --sw: 28px; }
	.editor :global(.ui-seg) { max-width: 100%; flex-wrap: wrap; height: auto; }
	.ro { gap: 4px; }
	.ro-name { font: var(--t-headline); }
	.ro-desc, .ro-note { margin: 0; }
	.ro-note { color: var(--text-muted); font: var(--t-footnote); }
	.pv .preview { --hl: var(--accent); position: relative; display: block; max-width: 420px; margin-inline: auto; border: 1px solid var(--line-strong); border-radius: 12px; overflow: hidden; contain: paint; clip-path: inset(0 round 12px); isolation: isolate; }
	.pv { flex: none; background: var(--bg); padding: 12px 16px; box-shadow: inset 0 -1px 0 var(--line); }
	.pv summary { display: none; }
	@media (max-width: 767px) {
		.editor { width: 100%; height: 100dvh; border-radius: 0; padding-bottom: env(safe-area-inset-bottom); }
		.editor .preview { grid-template-columns: minmax(0, 1fr); }
		.pv { padding-block: 8px; }
		.pv summary { display: list-item; cursor: pointer; color: var(--text-muted); font: var(--t-caption); letter-spacing: .08em; text-transform: uppercase; }
		.pv[open] summary { margin-bottom: 8px; }
	}
	header { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding-block: 12px; padding-inline: 16px 12px; box-shadow: inset 0 -1px 0 var(--line); }
	h2 { margin: 0; font: var(--t-headline); }
	.scroll { flex: 1; min-height: 0; display: grid; overflow-x: hidden; align-content: start; padding: 0 16px 8px; overflow: auto; overscroll-behavior: contain; }
	.side { display: grid; align-content: start; }
	section { display: grid; align-content: start; gap: 12px; padding-block: 16px; box-shadow: inset 0 1px 0 var(--line); }
	h3 { display: flex; align-items: center; min-height: 20px; margin: 0; color: var(--text-muted); font: var(--t-caption); letter-spacing: .08em; text-transform: uppercase; }
	.field { display: grid; grid-template-columns: minmax(0, 1fr); gap: 8px; padding-block: 16px; font: var(--t-subhead); }
	/* The editor can open inside a settings card; keep that page's label-beside-field rule out. */
	.editor.editor .field { grid-template-columns: minmax(0, 1fr); }
	.editor.editor .field > span, .editor.editor .field > input { grid-area: auto; grid-column: 1; font: inherit; }
	.editor .field input { width: 100%; height: var(--row); padding: 0 12px; border: 0; border-radius: var(--r-btn); background: var(--surface-2); box-shadow: inset 0 0 0 1px var(--line-strong); color: var(--text); font: var(--t-body); }
	section :global(.ui-seg) { width: 100%; }
	/* Swatches: always two equal columns, one row height, names stay on one line (the grid drops to one column instead). The preview takes one column so its edges line up with the swatches. */
	.preview { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); column-gap: 12px; }
	.colours { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, var(--colw)), 1fr)); gap: 4px 12px; margin: 0; padding: 0; list-style: none; }
	.colours li { display: flex; align-items: center; justify-content: space-between; gap: 8px; min-width: 0; min-height: var(--row); }
	.col { display: flex; align-items: center; gap: 8px; cursor: pointer; }
	.col input { flex: none; width: var(--sw); height: var(--sw); padding: 0; border: 0; border-radius: 50%; background: none; cursor: pointer; transition: transform var(--dur-fast) var(--ease-out); }
	.col:active input { transform: scale(var(--press-round)); }
	.col input::-webkit-color-swatch-wrapper { padding: 0; }
	.col input::-webkit-color-swatch { border: 0; border-radius: 50%; box-shadow: inset 0 0 0 1px var(--line-strong); }
	@media (hover: hover) and (pointer: fine) { .col:hover input::-webkit-color-swatch { box-shadow: inset 0 0 0 1px var(--text-muted); } }
	.cname { font: var(--t-subhead); white-space: nowrap; }
	.badge { flex: none; min-width: 5ch; padding: 1px 6px; border-radius: var(--r-pill); background: color-mix(in srgb, var(--ok) 14%, transparent); color: var(--ok-text); font: var(--t-caption); line-height: 1.5; font-variant-numeric: tabular-nums; text-align: center; }
	.badge.low { background: color-mix(in srgb, var(--fail) 14%, transparent); color: var(--fail-text); }
	.hint { margin: 0; color: var(--text-muted); font: var(--t-footnote); }
	.sub { padding-top: 16px; box-shadow: inset 0 1px 0 var(--line); }
	/* Logo and Loading screen share one shape: 80px preview centred against two swatch columns (one when a name would not fit). */
	.logo-row { display: grid; grid-template-columns: 80px minmax(0, 1fr); gap: 8px; align-items: center; }
	.logo-row .colours { grid-template-columns: repeat(auto-fill, minmax(min(100%, var(--logow)), 1fr)); column-gap: 8px; }
	.logo-prev { display: grid; place-items: center; width: 80px; height: 80px; border-radius: var(--r-card); background: var(--bg); box-shadow: 0 0 0 1px var(--line); }
	/* Loading screen: the app's loader in miniature, logo inside the circle line with the arc turning. */
	.ld svg { position: absolute; inset: 0; width: 100%; height: 100%; overflow: visible; }
	.ld-mark { display: block; }
	.ld-ring { animation: ld-turn 1.17s linear infinite; }
	@keyframes ld-turn { to { transform: rotate(360deg); } }
	@media (prefers-reduced-motion: reduce) { .ld-ring { animation: none; } }
	/* Settings rows: label above, control full width; switches share the row height. */
	.line { display: grid; gap: 8px; font: var(--t-subhead); }
	.ftiles { display: grid; grid-template-columns: repeat(auto-fill, minmax(96px, 1fr)); gap: 8px; }
	.ftile { display: grid; grid-template-rows: 26px auto; place-items: center; gap: 0; min-width: 0; height: 54px; padding: 5px 8px; border: 0; border-radius: calc(10px * var(--radius-scale, 1)); background: var(--surface-2); box-shadow: inset 0 0 0 1px var(--line); color: var(--text-muted); font: inherit; cursor: pointer; transition: box-shadow .15s, color .15s; }
	.ftile .ft-aa { font-size: 21px; line-height: 26px; color: var(--text); }
	.ftile .ft-ico { display: grid; place-items: center; width: 26px; height: 26px; border-radius: 50%; border: 1px dashed currentColor; opacity: .8; }
	.ftile .ft-n { max-width: 100%; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; font: var(--t-footnote); }
	@media (hover: hover) { .ftile:not([aria-checked='true']):hover { color: var(--text); } }
	.ftile[aria-checked='true'] { background: var(--seg-thumb, var(--surface-2)); color: var(--text); font-weight: 600; box-shadow: inset 0 0 0 2px var(--accent); }
	.ftile:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
	.line.range { grid-template-columns: minmax(0, 1fr) auto; align-items: center; column-gap: 12px; }
	/* Text & shape switches: Thick edges on top, Glow and Glass side by side under it. */
	.sws { display: grid; grid-template-columns: auto auto; justify-content: start; gap: 4px 16px; }
	.sws > :first-child { grid-column: 1 / -1; }
	@media (min-width: 768px) { .sws > .switch { min-height: 28px; } }
	.line.shg > :global(.ui-seg) { min-width: 0; }
	.line.range > span { grid-column: 1 / -1; }
	.line input[type='range'] { width: 100%; min-width: 0; height: var(--row); margin: 0; accent-color: var(--accent); }
	/* Particles: one native list (12 kinds would never fit a segmented row), same height and fill as the name field. */
	.pick { width: 100%; min-width: 0; height: var(--row); padding: 0 12px; border: 0; border-radius: var(--r-btn); background-color: var(--surface-2); box-shadow: inset 0 0 0 1px var(--line-strong); color: var(--text); font: var(--t-body); cursor: pointer; }
	.pick:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
	output { min-width: 4ch; color: var(--text-muted); font-variant-numeric: tabular-nums; text-align: end; }
	section > :global(.switch) { min-height: var(--row); }
	footer { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 8px; padding: 12px 16px; box-shadow: inset 0 1px 0 var(--line); }
	/* Wide screens: two equal columns split by a rule; colours on the left, text, shape and effects on the right, headers on one line. */
	@media (min-width: 768px) {
		.scroll { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); }
		.field { grid-column: 1 / -1; }
		.scroll > section { padding-inline-end: 16px; border-inline-end: 1px solid var(--line); }
		/* Logo and Loading screen rules run to the column divider like the section rules do. */
		.scroll > section > .sub { margin-inline-end: -16px; }
		.side > section { padding-inline-start: 16px; }
	}
	/* MOCK (18732): pages. Name line and page tabs above; each page fits the card on desktop. */
	.top { flex: none; display: grid; gap: 8px; padding: 10px 16px 12px; box-shadow: inset 0 -1px 0 var(--line); }
	.top .field { padding-block: 0; }
	.top .ro { display: grid; grid-template-columns: auto minmax(0, 1fr); align-items: baseline; column-gap: 12px; }
	.top .ro .ro-note { grid-column: 1 / -1; }
	.top .ro .ro-desc { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--text-muted); }
	.top :global(.ui-seg) { width: 100%; }
	.lgs > .sub:first-child { padding-top: 0; box-shadow: none; }
	.scroll > section { box-shadow: none; }
	.hd2 { flex: none; box-shadow: inset 0 -1px 0 var(--line); }
	@media (min-width: 768px) {
		.hd2 { display: grid; grid-template-columns: 340px minmax(0, 1fr); column-gap: 24px; align-items: stretch; padding: 16px; }
		.hd2 .pv, .hd2 .top { box-shadow: none; padding: 0; background: none; }
		.hd2 .pv .preview { max-width: none; }
		.hd2 .top { display: flex; flex-direction: column; justify-content: space-between; gap: 16px; padding: 4px 0; }
		.hd2 .top .ro { grid-template-columns: minmax(0, 1fr); row-gap: 8px; }
		.hd2 .top .ro .ro-desc { white-space: normal; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; }
		.hd2 .top .ro-name { font-size: 22px; line-height: 28px; font-weight: 650; }
		.scroll > section { padding-block: 12px; gap: 10px; }
		.scroll.pg-colours { grid-template-columns: minmax(0, 1fr); }
		.scroll.pg-colours > section { border-inline-end: 0; padding-inline-end: 0; }
		.pg-colours .colours { grid-template-columns: repeat(3, minmax(0, 1fr)); }
		.scroll > section + section { padding-inline: 16px 0; border-inline-end: 0; }
	}
	/* MOCK (18732): tiny real samples beside each colour, and the preview's "where is it used" rings. */
	.colours .col { min-width: 0; flex: 1 1 auto; }
	.colours .cname { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
	@media (max-width: 767px) { .colours { grid-template-columns: minmax(0, 1fr) !important; } }
	.smp { flex: none; display: inline-flex; margin-inline-start: auto; }
	.colours li { justify-content: flex-start; }
	.s-aa { display: grid; place-items: center; width: 30px; height: 20px; border-radius: 5px; font: 600 12px/1 var(--font-ui); box-shadow: inset 0 0 0 1px var(--line); }
	.s-btn { width: 30px; height: 14px; border-radius: 999px; }
	.s-pill { display: inline-flex; align-items: center; width: 30px; height: 16px; padding-inline: 4px; border-radius: 999px; }
	.s-pill i, .s-box i { display: block; width: 6px; height: 6px; border-radius: 50%; }
	.s-box { display: grid; place-items: center; width: 22px; height: 18px; border-radius: 4px; }
	.s-box i { width: 10px; height: 2px; border-radius: 1px; }
	.s-shade { display: grid; place-items: center; width: 26px; height: 20px; border-radius: 4px; }
	.s-shade i { display: block; width: 14px; height: 10px; border-radius: 3px; }
	.fixedfont { margin: 0; font-size: 16px; }
	.fixedfont .muted { color: var(--text-muted); font: var(--t-footnote); }
	:global(.tmini-probe), :global(.tmini-probe *), :global(.tmini-probe *::before), :global(.tmini-probe *::after) { transition: none !important; }
	:global(.tmini-dim) { filter: brightness(0.7) saturate(0.7); }
	:global(.tmini-dim .tmini-hl) { outline: 6px solid var(--hl, #ffd400) !important; outline-offset: 3px; animation: tmini-pulse 1.1s ease-in-out infinite; }
	@keyframes -global-tmini-pulse { 50% { outline-color: color-mix(in srgb, var(--hl, #ffd400) 35%, transparent); } }
	@media (prefers-reduced-motion: reduce) { :global(.tmini-dim .tmini-hl) { animation: none; } }
	.spotnone { position: absolute; inset-inline: 0; bottom: 8px; width: max-content; margin-inline: auto; padding: 4px 10px; border-radius: 999px; background: rgb(0 0 0 / 0.75); color: #fff; font: 600 12px/1.2 var(--font-ui); }
	/* MOCK (18732): preview half. Desktop: the live preview fills the left half; name, tabs and controls on the right, scrolling there if needed. */
	@media (min-width: 1024px) {
		.editor.v4 { display: grid; width: min(1120px, 92vw); height: calc(100dvh - 48px); grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); grid-template-rows: auto auto minmax(0, 1fr) auto; grid-template-areas: 'h h' 'pv top' 'pv sc' 'f f'; }
		.v4 > header { grid-area: h; }
		.v4 > footer { grid-area: f; }
		.v4 .hd2 { display: contents; }
		.v4 .hd2 .pv { grid-area: pv; align-self: start; padding: 20px; }
		.v4 .hd2 .top { grid-area: top; padding: 20px 20px 12px 4px; gap: 14px; justify-content: flex-start; }
		.v4 > .scroll { grid-area: sc; padding: 0 20px 12px 4px; grid-template-columns: minmax(0, 1fr) !important; }
		.v4 > .scroll > section + section { padding-inline: 0; }
		.v4 .pg-colours .colours { grid-template-columns: repeat(2, minmax(0, 1fr)); }
		.v4 .pg-colours .colours, .v4 .scroll { overflow-y: auto; }
	}
	@media (max-width: 1023px) { .pv .preview { max-width: none; } }
	@media (min-width: 768px) and (max-width: 1023px) {
		.editor { height: calc(100dvh - 48px); }
		.hd2 { display: block; padding: 0; }
		.hd2 .pv { padding: 12px 16px; }
		.hd2 .top { display: grid; padding: 10px 16px 12px; box-shadow: inset 0 1px 0 var(--line); }
	}
	/* MOCK (18732): the five layouts. */
	.vpill { display: inline-flex; gap: 2px; margin-inline: auto 8px; padding: 2px; border-radius: 999px; background: var(--surface-2); box-shadow: inset 0 0 0 1px var(--line); }
	.vpill button { min-width: 30px; height: 24px; padding: 0 6px; border: 0; border-radius: 999px; background: none; color: var(--text-muted); font: 600 11px/1 var(--font-ui); cursor: pointer; }
	.vpill button.on { background: var(--accent-fill, var(--accent)); color: #fff; }
	.vpill button:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
	.zoomer { transform-origin: 0 0; transition: transform 230ms cubic-bezier(0.22, 1, 0.36, 1); will-change: transform; }
	/* First view zooms in from the whole page. */
	@starting-style { .zbox .zoomer { transform: translate(0px, 0px) scale(1); } }
	.hd2 { position: relative; }
	.loupe, .fstrip { position: relative; overflow: hidden; contain: paint; border-radius: 12px; border: 1px solid var(--line-strong); background: var(--bg); }
	.loupe { position: absolute; z-index: 4; top: 24px; left: calc(100% - 300px); width: 280px; height: 158px; box-shadow: 0 18px 40px -12px rgb(0 0 0 / 0.6), 0 0 0 3px var(--accent); border-radius: 18px; animation: loupe-in 220ms ease-out both; }
	@keyframes loupe-in { from { opacity: 0; transform: scale(0.92); } }
	.loupe-l { position: absolute; z-index: 2; top: 8px; left: 8px; padding: 3px 8px; border-radius: 999px; background: rgb(0 0 0 / 0.75); color: #fff; font: 600 11px/1.2 var(--font-ui); }
	.loupe .zoomer, .fstrip .zoomer { width: 100%; }
	.fstrip { height: 84px; margin: 8px 16px 0; }
	@media (max-width: 767px) { .loupe { top: auto; bottom: -40px; left: auto; right: 12px; width: 180px; height: 101px; } .v5 .top .ro-note, .v5 .top .ro-desc { display: none; } }
	.fs-empty { display: grid; place-items: center; height: 100%; color: var(--text-muted); font: var(--t-footnote); }
	.hint4 { position: absolute; left: 8px; bottom: 8px; padding: 4px 10px; border-radius: 999px; background: rgb(0 0 0 / 0.7); color: #fff; font: 600 12px/1.2 var(--font-ui); pointer-events: none; }
	.v4 .preview { cursor: crosshair; }
	.epop { position: absolute; z-index: 5; width: 230px; max-height: 70%; overflow: auto; padding: 8px 10px; border-radius: 12px; background-color: var(--bg); background-image: linear-gradient(var(--surface-1), var(--surface-1)); box-shadow: 0 16px 36px -10px rgb(0 0 0 / 0.6), 0 0 0 1px var(--line-strong); cursor: default; }
	.epop-h { display: flex; align-items: center; justify-content: space-between; margin-bottom: 4px; color: var(--text-muted); font: var(--t-caption); text-transform: uppercase; letter-spacing: .06em; }
	.epop-x { width: 24px; height: 24px; border: 0; border-radius: 50%; background: var(--surface-2); color: var(--text); cursor: pointer; }
	.epop .colours { grid-template-columns: minmax(0, 1fr) !important; }
	@media (prefers-reduced-motion: reduce) { .zoomer { transition: none; } .loupe { animation: none; } }
	/* V1, V2, V5: a compact window. */
	@media (min-width: 768px) {
		.v1, .v2, .v5 { width: min(960px, calc(100vw - 32px)); }
		.editor.v5 { height: calc(100dvh - 48px); }
		.v5 .hd2 { display: block; padding: 12px 16px 0; }
		.v5 .hd2 .pv { padding: 0; }
		.v5 .hd2 .pv .preview { width: min(100%, 540px); max-width: none; }
		.v5 .fstrip { height: 84px; margin: 8px auto 0; width: min(100%, 540px); }
		.v5 .hd2 .top { display: grid; padding: 8px 0; gap: 6px; }
		.v5 .hd2 .top .ro-note { display: none; }
	}
	/* V3: a slim drawer; the real page behind is the preview. */
	.ed-dim.off { display: none; }
	.v3 .pv, .v3 .spotnone { display: none; }
	.editor.v3 { inset: 0 0 0 auto; margin: 0; width: min(400px, 100vw); height: 100dvh; border-radius: 0; }
	.v3 .hd2 { display: block; padding: 0; }
	.v3 .hd2 .top { display: grid; padding: 12px 16px; }
	.v3 .scroll { grid-template-columns: minmax(0, 1fr) !important; }
	.v3 .scroll > section + section { padding-inline: 0; }
	.v3 .colours { grid-template-columns: minmax(0, 1fr) !important; }
	@media (max-width: 767px) { .editor.v3 { inset: auto 0 0 0; width: 100%; height: 66dvh; border-radius: 16px 16px 0 0; } }
	:global(.tm-page .tm-pg) { outline: 2px solid var(--accent) !important; outline-offset: 2px; animation: tm-pg-pulse 1.1s ease-in-out infinite; }
	@keyframes -global-tm-pg-pulse { 50% { outline-color: color-mix(in srgb, var(--accent) 30%, transparent); } }
	@media (prefers-reduced-motion: reduce) { :global(.tm-page .tm-pg) { animation: none; } }
	/* MOCK (18732): the magnifiers. A reserved space under the preview (M1, M2, M5); M3 sits in the preview's corner, M4 right on the spot. Nothing covers the name, description or controls. */
	.pv { position: relative; }
	.magzone { position: relative; height: 196px; margin-top: 10px; }
	.magzone.m5z { height: 112px; }
	.mz-empty { display: grid; place-items: center; height: 100%; border: 1px dashed var(--line); border-radius: 12px; color: var(--text-muted); font: var(--t-footnote); }
	.mchip { display: inline-block; max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; padding: 3px 9px; border-radius: 999px; background: var(--surface-2); box-shadow: inset 0 0 0 1px var(--line); color: var(--text); font: 600 11px/1.3 var(--font-ui); }
	.zoomer .tmini, .m1c .zoomer, .m2b .zoomer, .m4 .zoomer, .m5b .zoomer, .m3 .zoomer { width: 100%; }
	.m1, .m2, .m4 { transition: left 260ms cubic-bezier(0.2, 0.7, 0.2, 1), top 260ms cubic-bezier(0.2, 0.7, 0.2, 1); }
	.m1 { position: absolute; top: 4px; display: grid; justify-items: center; gap: 6px; width: var(--ms, 160px); }
	.m1c, .m4 { width: 160px; height: 160px; border-radius: 50%; overflow: hidden; contain: paint; background: var(--bg); box-shadow: 0 0 0 2px var(--accent), 0 10px 24px -8px rgb(0 0 0 / 0.55); }
	.m1c { width: var(--ms, 160px); height: var(--ms, 160px); }
	.m1c .zoomer { width: var(--ms, 160px); }
	.m2 { position: absolute; top: 8px; width: var(--m2w, 260px); height: calc(var(--m2h, 124px) + 26px); border-radius: 12px; overflow: hidden; contain: paint; background-color: var(--bg); background-image: linear-gradient(var(--surface-1), var(--surface-1)); box-shadow: 0 0 0 1px var(--line-strong), 0 12px 28px -10px rgb(0 0 0 / 0.55); }
	.m2h { display: flex; align-items: center; gap: 6px; height: 26px; padding: 0 8px; font: 600 11px/1 var(--font-ui); box-shadow: inset 0 -1px 0 var(--line); }
	.m2h i { width: 12px; height: 12px; border-radius: 3px; box-shadow: inset 0 0 0 1px var(--line-strong); }
	.m2h .mono { margin-inline-start: auto; color: var(--text-muted); font-family: var(--font-mono, ui-monospace, monospace); }
	.m2b { position: relative; height: var(--m2h, 124px); overflow: hidden; background: var(--bg); }
	.m2b .zoomer { width: var(--m2w, 260px); }
	@media (max-width: 767px) { .magzone { height: 134px; } .magzone.m5z { height: 104px; } .m5b { width: 100%; } }
	.m2line { position: absolute; left: 0; width: 100%; overflow: visible; pointer-events: none; z-index: 3; }
	.m2line line { stroke: var(--accent); stroke-width: 1.5; stroke-dasharray: 3 3; }
	.m2line circle { fill: var(--accent); }
	.m3 { position: absolute; z-index: 3; top: 8px; right: 8px; width: 30%; aspect-ratio: 4 / 3; border-radius: 10px; overflow: hidden; contain: paint; background: var(--bg); box-shadow: 0 0 0 1px var(--line-strong), 0 8px 20px -8px rgb(0 0 0 / 0.6); }
	.m3 .mchip { position: absolute; z-index: 2; left: 4px; bottom: 4px; font-size: 9px; padding: 1px 6px; }
	.m-fade { position: absolute; inset: 0; animation: m-fade 220ms ease-out both; }
	@keyframes m-fade { from { opacity: 0; } }
	.m4 { position: absolute; z-index: 3; width: 140px; height: 140px; }
	.m4 .zoomer { width: 140px; }
	.m5row { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; height: 100%; }
	.m5 { display: grid; align-content: start; gap: 6px; justify-items: start; }
	.m5b { width: 128px; height: 80px; border-radius: 10px; overflow: hidden; contain: paint; background: var(--bg); box-shadow: 0 0 0 1px var(--line-strong); }
	.m5b .zoomer { width: 128px; }
	@media (prefers-reduced-motion: reduce) { .m1, .m2, .m4 { transition: none; } .m-fade { animation: none; } }
	/* MOCK (18732): header = title bar (name + one muted line), then preview | docked close-up, then tabs over the controls. */
	.thead .tt { min-width: 0; display: grid; gap: 2px; }
	.thead h2 { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.tsub { margin: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--text-muted); font: var(--t-footnote); }
	.editor .hd2 { display: grid; grid-template-columns: minmax(0, 55fr) minmax(0, 45fr); gap: 16px; align-items: stretch; padding: 16px; }
	.editor .hd2 .pv { padding: 0; box-shadow: none; background: none; }
	.editor .hd2 .pv .preview { max-width: none; }
	.zbox { position: relative; display: flex; flex-direction: column; min-height: 0; border-radius: 12px; overflow: hidden; contain: paint; background: var(--bg); border: 1px solid var(--line-strong); }
	.zbox .m-fade { display: flex; flex-direction: column; }
	.zhead { flex: none; display: flex; align-items: center; gap: 8px; height: 32px; padding: 0 10px; background-color: var(--bg); background-image: linear-gradient(var(--surface-1), var(--surface-1)); box-shadow: inset 0 -1px 0 var(--line); font: 600 12px/1 var(--font-ui); }
	.zhead i { width: 14px; height: 14px; border-radius: 4px; box-shadow: inset 0 0 0 1px var(--line-strong); }
	.zhead .mono { color: var(--text-muted); font-family: var(--font-mono, ui-monospace, monospace); font-weight: 500; }
	.zpart { margin-inline-start: auto; color: var(--text-muted); font-weight: 500; }
	.zview { position: relative; flex: 1; min-height: 0; overflow: hidden; }
	.zbox .mz-empty { flex: 1; border: 0; }
	.nameedit { flex: none; display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 2fr); gap: 12px; padding: 0 16px 8px; }
	.nameedit .field { padding-block: 0; }
	.tabs { flex: none; display: flex; flex-wrap: wrap; justify-content: flex-end; align-items: center; gap: 8px; padding: 0 16px 8px; box-shadow: inset 0 -1px 0 var(--line); }
	.tabs .pgs { flex: 1 1 440px; min-width: 0; }
	.tabs .pgs :global(.ui-seg) { width: 100%; }
	.tabs .mode { flex: none; }
	@media (max-width: 767px) {
		.editor .hd2 { display: block; padding: 0; }
		.editor .hd2 .pv { padding: 8px 16px; }
		.zbox { height: 160px; margin: 0 16px 8px; }
		.nameedit { grid-template-columns: minmax(0, 1fr); }
	}
	/* MOCK (18732): the info card in the close-up box; it crossfades with the close-up. */
	.zbox .m-fade { position: absolute; inset: 0; z-index: 1; }
	.zinfo { position: absolute; inset: 0; display: flex; flex-direction: column; gap: 8px; padding: 16px 18px 12px; overflow: hidden; background-color: var(--bg); background-image: linear-gradient(var(--surface-1), var(--surface-1)); transition: opacity 220ms ease-out; }
	.zinfo.away { opacity: 0; pointer-events: none; }
	.zi-name { margin: 0; font: 650 22px/1.2 var(--font-ui); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.zi-by { display: flex; align-items: center; gap: 8px; color: var(--text); }
	.zi-ct { margin-inline-start: 4px; padding: 2px 10px; border: 0; border-radius: 999px; background: var(--surface-2); box-shadow: inset 0 0 0 1px var(--line); color: var(--text); font: 600 12px/1.4 var(--font-ui); text-decoration: none; cursor: pointer; }
	.zi-tags { display: flex; flex-wrap: wrap; gap: 6px; }
	.zi-tag { padding: 2px 8px; border-radius: 999px; background: var(--surface-2); color: var(--text); font: 600 11px/1.4 var(--font-ui); }
	.zi-tag.b { background: color-mix(in srgb, var(--accent) 16%, var(--surface-2)); }
	.zi-tag.cz { background: color-mix(in srgb, var(--ok) 18%, var(--surface-2)); }
	.zi-meta { display: flex; gap: 12px; color: var(--text-muted); }
	.zi-desc { margin: 0; color: var(--text); display: -webkit-box; -webkit-line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden; }
	.zi-note { margin: 0; color: var(--text-muted); }
	.zi-hint { margin: auto 0 0; color: var(--text-faint, var(--text-muted)); }
	@media (prefers-reduced-motion: reduce) { .zinfo { transition: none; } }
	@media (max-width: 767px) { .zinfo { padding: 10px 12px 8px; gap: 5px; } .zi-name { font-size: 18px; } .zi-desc { -webkit-line-clamp: 2; } .zi-note { display: none; } .zi-tags { flex-wrap: nowrap; overflow: hidden; } }
	/* MOCK (18732): Effects page fits with no scroll: compact two columns. */
	.editor .scroll[class*='pg-'] > section { gap: 12px; padding-block: 12px; }
	.editor .pg-effects { --row: 36px; }
	.sw2 { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
	.sw2 > :global(.switch) { min-height: var(--row); }
	.prow { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.2fr); gap: 12px; align-items: center; }
	.amt { display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; gap: 8px; }
	.amt input[type='range'] { width: 100%; min-width: 0; height: var(--row); margin: 0; accent-color: var(--accent); }
	.vh { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
	.lpair { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
	.lcard { display: grid; gap: 8px; align-content: start; }
	.lname { margin: 0; }
	.lcard .logo-row { grid-template-columns: minmax(0, 1fr); justify-items: start; }
	.lcard .logo-prev { width: 64px; height: 64px; }
	.lcard .colours { grid-template-columns: 1fr 1fr !important; width: 100%; gap: 4px 8px; }
	/* Names never cut off: fit in full, wrap to a second line if a translation is long. */
	.lcard .colours { grid-template-columns: repeat(2, minmax(max-content, 1fr)) !important; }
	.lcard .colours .cname { overflow: visible; text-overflow: clip; white-space: normal; line-height: 1.2; }
	/* Tab bar: one divider below, equal room above and below. */
	.editor .hd2 { box-shadow: none; }
	.editor .tabs { padding: 12px 16px; margin: 0; border: 0; box-shadow: inset 0 -1px 0 var(--line); }
	/* Colours page: heading and the Light/Dark switch share one row so the page fits. */
	.editor .pg-colours > section { grid-template-columns: minmax(0, 1fr) auto; align-items: center; }
	.editor .pg-colours > section > :not(h3):not(:global(.ui-seg)) { grid-column: 1 / -1; }
	.editor .pg-colours > section > :global(.ui-seg) { width: auto; min-width: 200px; }
	/* Short desktop screens: the preview row narrows (16:9, 55/45 kept) so every tab fits without scrolling. */
	@media (min-width: 768px) and (max-height: 820px) {
		.editor .hd2 { width: min(100%, var(--hdw, 560px)); margin-inline: auto; }
		.editor .zinfo { overflow: hidden; gap: 6px; }
		.editor .zi-name { font-size: 16px; line-height: 1.2; }
		.editor .zi-row { display: flex; align-items: center; gap: 8px; min-width: 0; overflow: hidden; white-space: nowrap; }
		.editor .zi-row > * { flex: none; margin: 0; flex-wrap: nowrap; }
		.editor .zi-row .zi-tags { overflow: hidden; }
		.editor .zi-desc { display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; margin: 0; }
		.editor .zi-note, .editor .zi-hint { display: none; }
	}
	.zi-row { display: contents; }
	/* MOCK (18732): grouped colours, four columns, Auto chips. */
	.cgrid { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 16px; grid-column: 1 / -1; }
	.ccol, .cgrp { display: grid; gap: 4px; align-content: start; min-width: 0; }
	.ccol { gap: 8px; }
	.gname { color: var(--text-faint); font: 600 11px/16px var(--font-ui); letter-spacing: .06em; text-transform: uppercase; }
	.gbtn { justify-self: start; padding: 0; background: none; border: 0; cursor: pointer; }
	.cgrid .colours { grid-template-columns: minmax(0, 1fr) !important; gap: 4px; margin: 0; padding: 0; }
	.cgrid .colours li { min-height: 32px; }
	.auto { flex: none; height: 20px; padding: 0 7px; border: 0; border-radius: var(--r-pill); background: transparent; box-shadow: inset 0 0 0 1px var(--line-strong); color: var(--text-muted); font: 600 11px/20px var(--font-ui); cursor: pointer; }
	.auto.on { background: var(--accent-soft); box-shadow: none; color: var(--accent-text); }
	.auto:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
	/* MOCK (18732): own media controls. */
	.prow3 { display: grid; grid-template-columns: auto 52px minmax(0, 1fr); gap: 8px; align-items: center; }
	.chr { text-align: center; padding: 0 4px; }
	.up { display: inline-grid; place-items: center; width: auto; padding: 0 12px; }
	.sl { font: var(--t-footnote); color: var(--text-muted); }
	.amt:has(.sl) { grid-template-columns: auto minmax(0, 1fr) auto; }
	.amt:has(.sl ~ input ~ input) { grid-template-columns: auto minmax(0, 1fr) minmax(0, 1fr) auto; }
	.tintrow { display: flex; gap: 8px; align-items: center; min-width: 0; }
	.tcol, .ofont input { width: 32px; height: 32px; padding: 0; border: 0; background: none; }
	.chk { display: inline-flex; align-items: center; gap: 6px; font: var(--t-footnote); color: var(--text-muted); }
	.where { display: flex; flex-wrap: wrap; gap: 4px 14px; }
	.lnk { padding: 0; border: 0; background: none; color: var(--accent-text); font: 600 12px/1.2 var(--font-ui); cursor: pointer; }
	.lim { font: var(--t-footnote); color: var(--text-faint); }
	.uperr { margin: 0; color: var(--fail-text, var(--fail)); font: var(--t-footnote); }
	.warnchip { margin-inline: 8px 6px; padding: 1px 8px; border-radius: var(--r-pill); background: color-mix(in srgb, var(--wait) 18%, transparent); color: var(--wait-text, var(--wait)); font: 600 11px/18px var(--font-ui); }
	.drop { display: grid; place-items: center; gap: 4px; min-height: 120px; padding: 12px; border: 1.5px dashed var(--line-strong); border-radius: var(--r-card); background: var(--surface-2); color: var(--text); cursor: pointer; text-align: center; }
	.drop span { font: var(--t-footnote); color: var(--text-muted); }
	.bthumb { position: relative; height: 140px; overflow: hidden; border-radius: var(--r-card); box-shadow: 0 0 0 1px var(--line); }
	.bthumb img, .bthumb video { width: 100%; height: 100%; object-fit: cover; display: block; }
	.bta { position: absolute; right: 8px; bottom: 8px; display: flex; gap: 6px; }
	.bta .up { height: 28px; }
	.pos { display: grid; grid-template-columns: repeat(3, 14px); gap: 3px; justify-self: start; }
	.pos button { width: 14px; height: 14px; padding: 0; border: 0; border-radius: 3px; background: var(--surface-3); box-shadow: inset 0 0 0 1px var(--line-strong); cursor: pointer; }
	.pos button.on { background: var(--accent); box-shadow: none; }
	.nudge { display: flex; gap: 4px; }
	.nudge .snap { white-space: nowrap; }
	.nudge button { min-width: 28px; height: 28px; padding: 0 6px; border: 0; border-radius: var(--r-btn); background: var(--surface-2); box-shadow: inset 0 0 0 1px var(--line-strong); color: var(--text); cursor: pointer; }
	.logo-prev.drag { cursor: grab; touch-action: none; }
	.ownfonts { display: grid; gap: 4px; }
	.ofont { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; gap: 10px; align-items: baseline; }
	.ofs { font-size: 18px; white-space: nowrap; }
	.ofn { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font: var(--t-footnote); color: var(--text-muted); }
	.editor .scroll.pg-background, .editor .scroll.pg-logo { --row: 32px; }
	.zi-in { width: 100%; min-width: 0; padding: 4px 8px; border: 0; border-radius: var(--r-btn); background: var(--surface-2); box-shadow: inset 0 0 0 1px var(--line-strong); color: var(--text); font: inherit; }
	input.zi-in { height: 32px; }
	.zi-ta { resize: none; font: var(--t-footnote); }
	.zi-in:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
	.zi-count { justify-self: end; font: var(--t-caption); color: var(--text-faint); }
	@media (max-width: 1023px) { .cgrid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
	@media (max-width: 560px) { .cgrid { grid-template-columns: minmax(0, 1fr); } .lpair, .sw2 { grid-template-columns: minmax(0, 1fr); } .prow { grid-template-columns: minmax(0, 1fr); } .prow3 { grid-template-columns: auto 52px minmax(0, 1fr); } }
	/* One row pattern: swatch + name | sample 32×20 | contrast 40px | Auto 40px. Every slot keeps its width. */
	.cgrid .colours li.crow { display: grid; grid-template-columns: minmax(0, 1fr) 28px 34px 32px; align-items: center; column-gap: 6px; min-height: 32px; }
	.cgrid .crow .col { gap: 6px; }
	.cgrid .crow .cname { font-size: 13px; }
	.cgrid .crow input[type='color'] { width: 22px; height: 22px; flex: none; }
	.cgrid .crow .col { min-width: 0; }
	.cgrid .crow .cname { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.cgrid .smp { display: grid; place-items: center; width: 28px; height: 18px; border-radius: 5px; overflow: hidden; }
	.cgrid .smp b { font: 700 11px/1 var(--font-ui); }
	.cgrid .smp .s-btn { display: grid; place-items: center; width: 24px; height: 12px; border-radius: 999px; }
	.cgrid .smp .s-btn b { font-size: 8px; }
	.cgrid .smp .s-pill { display: flex; align-items: center; width: 24px; height: 12px; padding-inline: 3px; border-radius: 999px; }
	.cgrid .smp .s-pill i { width: 6px; height: 6px; border-radius: 50%; }
	.cgrid .smp .s-card { width: 18px; height: 10px; border-radius: 3px; }
	.cgrid .badge { justify-self: stretch; min-width: 0; padding: 0; font-size: 10.5px; line-height: 18px; letter-spacing: -.01em; }
	.cgrid .badge.none { background: none; color: var(--text-faint); }
	.cgrid .auto, .cgrid .auto-slot { justify-self: stretch; width: 32px; height: 18px; }
	.cgrid .auto { padding: 0; border: 0; border-radius: var(--r-pill); background: transparent; box-shadow: inset 0 0 0 1px var(--line-strong); color: var(--text-muted); font: 600 10px/18px var(--font-ui); }
	.cgrid .auto.on { background: transparent; box-shadow: inset 0 0 0 1px var(--line-strong); color: var(--text); }
	.cgrid .auto:not(.on) { opacity: 0; }
	.cgrid .crow:hover .auto:not(.on), .cgrid .auto:not(.on):focus-visible { opacity: .7; box-shadow: inset 0 0 0 1px var(--line); }
	@media (hover: none) { .cgrid .auto:not(.on) { opacity: .6; } }
	.editor > header, .editor header:first-child { padding: 12px 16px; }
	/* MOCK (18732): Colours tab (V3a, strips + mock). 8/12 rhythm. */
	.cva { grid-column: 1 / -1; display: grid; gap: 12px; min-width: 0; }
	.gname { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.lico { flex: none; }
	/* Swatch strip. */
	.strip { display: flex; height: 48px; border-radius: var(--r-card); overflow: hidden; box-shadow: 0 0 0 1px var(--line); }
	.ssw { position: relative; flex: 1 1 0; min-width: 0; display: grid; cursor: pointer; transition: flex-grow 200ms cubic-bezier(0.22, 1, 0.36, 1); }
	.sfill { position: relative; display: block; }
	.ssw + .ssw .sfill { box-shadow: inset 1px 0 0 color-mix(in srgb, var(--bg) 70%, transparent); }
	.sfill input { position: absolute; inset: 0; width: 100%; height: 100%; opacity: 0; cursor: pointer; }
	.ssw:hover, .ssw:focus-within { flex-grow: 1.6; }
	.ssw:focus-within { outline: 2px solid var(--accent); outline-offset: -2px; z-index: 1; }
	.sname { position: absolute; inset: auto 4px 4px 4px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; padding: 0 4px; border-radius: 4px; background: color-mix(in srgb, var(--surface-1) 85%, transparent); color: var(--text); font: 600 10px/16px var(--font-ui); pointer-events: none; opacity: 0; transition: opacity 150ms ease-out; }
	.ssw:hover .sname, .ssw:focus-within .sname { opacity: 1; }
	.slink { position: absolute; top: 4px; right: 4px; display: grid; place-items: center; width: 16px; height: 16px; border-radius: 50%; background: color-mix(in srgb, var(--surface-1) 80%, transparent); color: var(--text-muted); pointer-events: none; }
	.slink :global(.lico) { width: 10px; height: 10px; }
	/* The small mock per place. */
	.pmock { display: grid; place-items: center; height: 64px; border-radius: 8px; box-shadow: inset 0 0 0 1px var(--line); overflow: hidden; }
	.pm-card { display: grid; align-items: end; width: 64px; height: 40px; padding: 4px; border-radius: 6px; }
	.pm-card i { height: 8px; border-radius: 3px; }
	.pm-txt { display: grid; font: 600 13px/1.2 var(--font-ui); }
	.pm-txt small { font: 500 10px/1.3 var(--font-ui); }
	.pm-btns { display: grid; gap: 4px; justify-items: center; font: 600 11px/1 var(--font-ui); }
	.pm-btn { padding: 4px 12px; border-radius: 999px; font-style: normal; }
	.pm-alerts { display: grid; grid-template-columns: 1fr 1fr; gap: 4px; }
	.pm-alerts > i { display: flex; align-items: center; width: 28px; height: 12px; padding-inline: 4px; border-radius: 999px; }
	.pm-alerts > i i { width: 6px; height: 6px; border-radius: 50%; }
	/* Colours: strips beside a small mock, with a live caption. */
	.cva { grid-template-columns: repeat(2, minmax(0, 1fr)); }
	.place { display: grid; grid-template-columns: 96px minmax(0, 1fr); gap: 12px; align-items: center; padding: 8px; border-radius: var(--r-card); background: var(--surface-2); }
	.pbody { display: grid; gap: 8px; min-width: 0; }
	.phd { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; min-width: 0; }
	.pcap { flex: none; font: 500 11px/16px var(--font-ui); color: var(--text-faint); transition: color 150ms ease-out; }
	.pcap.on { color: var(--text); }
	.pcap .mono { color: var(--text-muted); text-transform: uppercase; }
	@media (prefers-reduced-motion: reduce) { .ssw, .pcap { transition: none; } }
	@media (max-width: 767px) { .cva { grid-template-columns: minmax(0, 1fr); gap: 8px; } }
	.zi-mode { display: inline-flex; align-items: center; gap: 2px; margin-inline-start: auto; }
	/* Logo decoration block: one grid, 36px controls, 8/12/16 spacing. */
	.ldk-hd { display: flex; align-items: center; justify-content: space-between; gap: var(--s-2); min-height: 32px; }
	.ldk-hd h3 { margin: 0; }
	.ghost:active { transform: scale(0.97); }
	.ghost { height: 32px; margin-inline-end: calc(-1 * var(--s-3)); padding: 0 var(--s-3); border: 0; border-radius: var(--r-btn); background: transparent; color: var(--text-muted); font: 600 13px/1 var(--font-ui); cursor: pointer; }
	.ghost:hover { background: var(--surface-2); color: var(--text); }
	@media (max-width: 560px) { .ghost { margin-inline-end: 0; padding-inline: var(--s-2); } }
	/* Locked font: a read-only sample card. */
	.fontcard { display: grid; gap: var(--s-1); padding: var(--s-3) var(--s-4); border-radius: var(--r-card); background: var(--surface-1); box-shadow: inset 0 0 0 1px var(--line); }
	.fc-sample { font-size: 22px; line-height: 1.2; color: var(--text); }
	.fc-body { font: var(--t-body, 14px/1.4 var(--font-ui)); color: var(--text-muted); }
	.fc-meta { display: flex; flex-wrap: wrap; align-items: center; gap: var(--s-1) var(--s-3); margin-top: var(--s-1); font: var(--t-footnote); color: var(--text-muted); }
	.fc-chip { height: 20px; padding: 0 8px; border-radius: var(--r-pill); box-shadow: inset 0 0 0 1px var(--line-strong); font-size: 11px; font-weight: 600; line-height: 20px; }
	.fc-new { justify-self: start; margin-inline-start: calc(-1 * var(--s-3)); }
	/* Shape: same slider row as Background/Logo (slider + fixed right-aligned value), 8px rhythm. */
	.line.range { grid-template-columns: minmax(0, 1fr) 44px; column-gap: var(--s-2); row-gap: var(--s-1); }
	.line.range output { text-align: end; font: var(--t-footnote); color: var(--text); font-variant-numeric: tabular-nums; }
	.line.range input[type='range'] { height: 28px; }
	section[aria-labelledby='th-ed-sh'] { display: grid; align-content: start; gap: var(--s-3); }
	.zi-tag, .zi-tag.b, .zi-tag.cz { height: 20px; padding: 0 8px; border-radius: var(--r-pill); background: transparent; box-shadow: inset 0 0 0 1px var(--line-strong); color: var(--text-muted); font-size: 11px; font-weight: 600; line-height: 20px; }
	/* MOCK (18732): one body height for every tab, so switching tabs never resizes the window; the window hugs it (no dead space). */
	@media (min-width: 768px) {
		.editor.v2 { --bodyh: clamp(300px, calc(100dvh - 430px), 340px); height: fit-content; max-height: calc(100dvh - 24px); }
		.editor.v2 .pg-colours > section { grid-template-rows: auto minmax(0, 1fr); }
		.editor.v2 .pg-colours .cva { align-self: stretch; grid-auto-rows: minmax(0, 1fr); }
		.editor.v2 .pg-colours .place { align-items: stretch; }
		.editor.v2 .pg-colours .pmock { height: auto; }
		.editor.v2 .pg-colours .pbody { grid-template-rows: auto minmax(48px, 1fr); }
		.editor.v2 .pg-colours .strip { height: auto; }
		.editor.v2 .pg-logo .lgs { align-content: stretch; grid-template-rows: minmax(0, 1fr); }
		/* Logo: decoration column 40%, the two marks 60% with a rule between them like the column divider. */
		.editor.v2 .scroll.pg-logo { grid-template-columns: minmax(0, 2fr) minmax(0, 3fr); }
		.editor.v2 .pg-logo .lpair { min-height: 0; gap: 0; }
		.editor.v2 .pg-logo .lpair > .lcard + .lcard { padding-inline-start: 16px; border-inline-start: 1px solid var(--line); }
		.editor.v2 .pg-logo .lpair > .lcard:first-child { padding-inline-end: 16px; }
		.editor.v2 .pg-logo .lcard { grid-template-rows: auto minmax(0, 1fr); align-content: stretch; min-height: 0; }
		.editor.v2 .pg-logo .lcard .logo-row { grid-template-rows: auto auto; align-content: start; align-items: start; min-height: 0; }
		/* Both previews: same box, same top edge, so the marks share a centre line and the colour lists start level. */
		.editor.v2 .pg-logo .lcard .logo-prev { width: auto; height: min(140px, calc(var(--bodyh) - 200px)); aspect-ratio: 1; }
		.editor.v2 .scroll[class*='pg-'] { flex: none; height: var(--bodyh); align-content: stretch; grid-auto-rows: minmax(0, 1fr); padding-bottom: 0; }
		.editor.v2 .scroll[class*='pg-'] > * { min-height: 0; }
	}
</style>
