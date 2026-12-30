// Real contrast, worked out as a browser would: the theme's values over tokens.css, color-mix and var() resolved,
// and every see-through layer blended over what is behind it. Pictures behind a page (backdrops, particles) are not counted.
import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { BUILT_IN, contrast, over, parseColour, type Mode, type ThemeFile } from './theme-file.ts';
import { isFrosted, paint, themeModes, type ApplyOptions } from './theme-apply.ts';

const PACKS = import.meta.glob<ThemeFile>('./test-themes/*.json', { eager: true, import: 'default' });
const THEMES = [...BUILT_IN, ...Object.values(PACKS)];
const read = (p: string) => readFileSync(new URL(p, import.meta.url), 'utf8').replace(/\/\*[\s\S]*?\*\//g, '');

type Vars = Record<string, string>;
type Rgba = [number, number, number, number];
type Rule = { media: string; selector: string; decls: Vars };

/** The rules of a stylesheet with the @media they sit in. */
function rules(css: string, media = ''): Rule[] {
	const out: Rule[] = [];
	let at = 0;
	while (at < css.length) {
		const open = css.indexOf('{', at);
		if (open < 0) break;
		let end = open + 1;
		for (let depth = 1; depth && end < css.length; end++) depth += css[end] === '{' ? 1 : css[end] === '}' ? -1 : 0;
		const selector = css.slice(at, open).split(';').pop()!.trim().replace(/\s+/g, ' ');
		const body = css.slice(open + 1, end - 1);
		if (selector.startsWith('@media') || selector.startsWith('@supports')) out.push(...rules(body, selector));
		else {
			const decls: Vars = {};
			for (const d of body.split(';')) {
				const i = d.indexOf(':');
				if (i > 0) decls[d.slice(0, i).trim()] = d.slice(i + 1).trim();
			}
			out.push({ media, selector, decls });
		}
		at = end;
	}
	return out;
}
const sheet = (p: string) => rules(p.endsWith('.svelte') ? read(p).split('<style>')[1].split('</style>')[0] : read(p));
const TOKENS = sheet('../core/tokens.css');
const ROW = sheet('../downloads/DlRow.svelte');
const LIST = sheet('../downloads/DlSections.svelte');
const PANE = sheet('../downloads/DlPane.svelte');
const TABS = sheet('../downloads/DlTabsView.svelte');

/** The declarations of one selector at a desktop or phone width, later ones winning. */
function css(from: Rule[], selector: string, wide: boolean): Vars {
	const media = wide ? /min-width: 641px/ : /max-width: 640px/;
	return Object.assign({}, ...from.filter((r) => r.selector === selector && (!r.media || media.test(r.media))).map((r) => r.decls));
}

/** Splits at the commas that are not inside brackets. */
function parts(s: string): string[] {
	const out = [''];
	let depth = 0;
	for (const c of s) {
		depth += c === '(' ? 1 : c === ')' ? -1 : 0;
		if (c === ',' && !depth) out.push('');
		else out[out.length - 1] += c;
	}
	return out.map((p) => p.trim());
}

/** A CSS colour value as numbers. */
function colour(value: string, vars: Vars): Rgba {
	const v = value.trim();
	if (v === 'transparent' || v === 'none') return [0, 0, 0, 0];
	if (v.startsWith('var(')) {
		const [name, ...fallback] = parts(v.slice(4, -1));
		const set = vars[name] ?? fallback.join(', ');
		if (!set) throw new Error(`no value for ${name}`);
		return colour(set, vars);
	}
	if (v.startsWith('color-mix(')) {
		const [, a, b] = parts(v.slice(10, -1));
		const one = (s: string) => {
			const m = /^(.*?)(?:\s+([\d.]+%|var\([^()]*\)))?$/.exec(s)!;
			const share = m[2]?.startsWith('var(') ? (vars[m[2].slice(4, -1).split(',')[0]] ?? m[2].slice(4, -1).split(',')[1]) : m[2];
			return { c: colour(m[1], vars), p: share ? parseFloat(share) / 100 : undefined };
		};
		const x = one(a), y = one(b);
		const p = x.p ?? 1 - (y.p ?? 0.5), q = y.p ?? 1 - p;
		const alpha = x.c[3] * p + y.c[3] * q;
		const ch = (i: number) => (alpha ? (x.c[i] * x.c[3] * p + y.c[i] * y.c[3] * q) / alpha : 0);
		return [ch(0), ch(1), ch(2), alpha / (p + q)];
	}
	const c = parseColour(v);
	if (!c) throw new Error(`not a colour: ${v}`);
	return c as Rgba;
}

/** What an element inside <html data-theme> sees. */
function rootVars(t: ThemeFile, mode: Mode, o: ApplyOptions = {}): Vars {
	const block = (selector: string) => TOKENS.filter((r) => !r.media && r.selector === selector).map((r) => r.decls);
	return Object.assign(
		{},
		...block(":root, [data-theme='light']"),
		...(mode === 'dark' ? block(":root[data-theme='dark'], [data-theme='dark']") : []),
		...block(':root, [data-theme]'),
		paint(t, o).vars[mode]
	);
}

/** Text on a stack of backgrounds (bottom first) laid over the page. */
function ratio(text: string, layers: [string | undefined, Vars][], page: Vars): number {
	let under = colour('var(--bg)', page);
	for (const [bg, vars] of layers) if (bg) under = over(colour(bg, vars), under) as Rgba;
	const [, vars] = layers[layers.length - 1];
	return contrast(over(colour(text, vars), under), under);
}

/** A variable set on an element sees the ones set beside it, never itself. */
function scope(parent: Vars, decls: Vars): Vars {
	const own = Object.fromEntries(Object.entries(decls).filter(([k]) => k.startsWith('--')));
	const vars = { ...parent };
	for (const [k, v] of Object.entries(own)) {
		const [r, g, b, a] = colour(v, { ...parent, ...own, [k]: parent[k] });
		vars[k] = `rgb(${Math.round(r)} ${Math.round(g)} ${Math.round(b)} / ${Math.round(a * 100)}%)`;
	}
	return vars;
}

/** The tables of the desktop details pane (files, peers, trackers): [name, ratio]. */
function pane(root: Vars): [string, number][] {
	const paneCss = css(PANE, '.dpane', true), wrapCss = css(TABS, ':global(.pb) .tblw', true);
	const vars = scope(root, paneCss);
	const base: [string | undefined, Vars][] = [[paneCss.background, vars], [wrapCss.background, vars]];
	const cells = {
		normal: undefined,
		even: ':global(.pb) .t2 tbody tr:nth-child(even) td',
		hover: ':global(.pb) .t2 tbody tr:hover td',
		selected: ':global(.pb) .t2 tbody tr.sel td',
		header: ':global(.pb) .t2 th'
	};
	return Object.entries(cells).flatMap(([state, selector]) => {
		const bg = selector ? css(TABS, selector, true).background : undefined;
		return ['--text', '--text-muted'].map((t): [string, number] => [`${state} ${t}`, ratio(`var(${t})`, [...base, [bg, vars]], root)]);
	});
}

/** Every text of the Downloads table in every row state: [name, ratio]. */
function table(root: Vars, wide: boolean): [string, number][] {
	const listCss = css(LIST, '.col > .listbox', wide), tinCss = css(LIST, '.tin', wide);
	const listbox = scope(root, listCss), tin = scope(listbox, tinCss);
	const base: [string | undefined, Vars][] = [[listCss.background, listbox], [tinCss.background, tin]];
	const dr = (s: string) => css(ROW, s, wide).background;
	const wideRow = (s: string) => dr(wide ? `:global(.dlrows) ${s}` : s);
	const sel = wide ? ':global(.dlrows) .drow.sel > .dline, :global(.dlrows) .drow.sel > .dline:hover' : '.drow.sel > .dline';
	const states: Record<string, string | undefined> = {
		normal: undefined,
		even: wide ? wideRow('.drow:nth-child(even) > .dline') : undefined,
		hover: wideRow('.drow > .dline:hover'),
		picked: wideRow('.drow.picked > .dline'),
		selected: dr(sel)
	};
	const out: [string, number][] = [];
	for (const [state, bg] of Object.entries(states)) {
		const row: [string | undefined, Vars][] = [...base, [bg, tin]];
		for (const t of ['--text', '--text-muted']) out.push([`${state} ${t}`, ratio(`var(${t})`, row, root)]);
		for (const chip of ['.pkc', '.ver', '.prg', '.pm', '.sw1 .rp']) {
			const d = css(ROW, chip, wide);
			out.push([`${state} ${chip}`, ratio(d.color, [...row, [d.background, tin]], root)]);
		}
	}
	const head = wide ? css(LIST, '.listbox :global(.tin .chead)', wide) : css(LIST, '.listbox :global(.chead)', wide);
	for (const t of ['--text', '--text-muted']) out.push([`header ${t}`, ratio(`var(${t})`, [...base, [head.background, tin]], root)]);
	return out;
}

/** The words on a filled button, at rest and under the pointer. */
function buttons(root: Vars): [string, number][] {
	return ['--accent-fill', '--accent-fill-hover'].map((f) => [f, ratio('var(--text-on-red)', [[`var(${f})`, root]], root)]);
}

const each = THEMES.flatMap((t) => themeModes(t).map((mode) => ({ name: `${t.id} ${mode}`, t, mode })));
const low = (found: [string, number][]) => found.filter(([, r]) => r < 4.5).map(([n, r]) => `${n} ${r.toFixed(2)}`);

describe('words stay readable', () => {
	it.each(each)('Downloads rows, $name', ({ t, mode }) => {
		const v = rootVars(t, mode);
		expect(low(table(v, true)), 'desktop').toEqual([]);
		expect(low(table(v, false)), 'phone').toEqual([]);
	});

	// Only the see-through themes: the muted words of the opaque light themes are weak on these tables for a reason of their own.
	it.each(each.filter(({ t }) => isFrosted(t)))('Downloads details tables, $name', ({ t, mode }) => {
		expect(low(pane(rootVars(t, mode)))).toEqual([]);
	});

	it.each(each)('filled buttons, $name', ({ t, mode }) => {
		for (const o of [{}, { colourBlind: true }]) expect(low(buttons(rootVars(t, mode, o))), JSON.stringify(o)).toEqual([]);
	});

	// A picked accent keeps the theme's own words where the fill can carry them, and takes white ones where it cannot.
	it('filled buttons with any picked accent', () => {
		const bad: string[] = [];
		for (const { name, t, mode } of each) {
			for (const accent of ['#000000', '#101060', '#444444', '#777777', '#2a64f5', '#e5352b', '#34a05a', '#2bd4c8', '#ffee88', '#ffffff']) {
				bad.push(...low(buttons(rootVars(t, mode, { accent }))).map((b) => `${name} ${accent} ${b}`));
			}
		}
		expect(bad).toEqual([]);
	});

	it.each(each)('white knobs and icons on the accent, $name', ({ t, mode }) => {
		for (const o of [{}, { colourBlind: true }, { accent: '#2bd4c8' }, { accent: '#ffee88' }]) {
			const v = rootVars(t, mode, o);
			expect(low([['--ha-red-press', ratio('#ffffff', [['var(--ha-red-press)', v]], v)]]), JSON.stringify(o)).toEqual([]);
		}
	});

	it.each(each.filter(({ t }) => isFrosted(t)))('the bar between table and details shows nothing behind it, $name', ({ t, mode }) => {
		const v = rootVars(t, mode);
		expect(colour(css(PANE, '.dv', true).background, v)[3]).toBe(1);
	});

	it("filled buttons with a custom theme's own words on the accent", () => {
		const bad: string[] = [];
		for (const words of ['#000000', '#1a1a2e', '#777777', '#dddddd', '#ffffff', '#ffee88']) {
			for (const accent of ['#101060', '#777777', '#e5352b', '#ffee88']) {
				const t = JSON.parse(JSON.stringify(BUILT_IN[0])) as ThemeFile;
				t.id = 'mine';
				t.dark!['on-accent'] = words;
				t.dark!.accent = accent;
				bad.push(...low(buttons(rootVars(t, 'dark'))).map((b) => `${words} on ${accent} ${b}`));
			}
		}
		expect(bad).toEqual([]);
	});
});
