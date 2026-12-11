// A theme file is data only: colours, a few numbers and choices from fixed lists. checkTheme cleans one the way the server does (internal/accounts/theme_file.go, same schema.json): unknown keys dropped, colours parsed, numbers clamped, and text nudged until it can be read.

import schema from './themes/schema.json';
import holyarrs from './themes/holyarrs.json';
import oledBlack from './themes/oled-black.json';
import neon from './themes/neon.json';
import emerald from './themes/emerald.json';
import holiday from './themes/holiday.json';
import retro from './themes/retro.json';
import paper from './themes/paper.json';
import highContrast from './themes/high-contrast.json';

export type Mode = 'light' | 'dark';
export type Palette = Record<string, string>;

export interface ThemeFile {
	format: 1;
	id: string;
	name: string;
	author: string;
	version: string;
	light?: Palette;
	dark?: Palette;
	type: { display: string; ui: string; weight: number; uppercase: boolean; tracking: number };
	shape: { radius: number; border: number; shadow: string };
	effects: { glass: boolean; glow: boolean; pattern: string; motion: string };
}

/** One value the check changed: a colour too faint to read, or one it could not read at all. */
export interface Nudge {
	mode: Mode;
	key: string;
	from: string;
	to: string;
}

export type Checked = { ok: true; theme: ThemeFile; nudged: Nudge[] } | { ok: false; error: string };

type Rgba = [number, number, number, number];

export const SCHEMA = schema;

/** The built-in themes, HolyArrs first. */
export const BUILT_IN = [holyarrs, oledBlack, neon, emerald, holiday, retro, paper, highContrast] as unknown as ThemeFile[];

/** Cleans a theme file (text or already parsed). */
export function checkTheme(input: unknown): Checked {
	let raw = input;
	if (typeof input === 'string') {
		if (new TextEncoder().encode(input).length > schema.maxBytes) return { ok: false, error: 'too big' };
		try {
			raw = JSON.parse(input);
		} catch {
			return { ok: false, error: 'not a theme file' };
		}
	} else {
		let text: string | undefined;
		try {
			text = JSON.stringify(input);
		} catch {
			return { ok: false, error: 'not a theme file' };
		}
		if (text === undefined || new TextEncoder().encode(text).length > schema.maxBytes) return { ok: false, error: 'too big' };
	}
	if (!isObj(raw)) return { ok: false, error: 'not a theme file' };
	const id = typeof raw.id === 'string' ? raw.id.trim().toLowerCase() : '';
	if (!new RegExp(schema.idPattern).test(id)) return { ok: false, error: 'bad id' };
	const name = plainText(raw.name, schema.nameMax);
	if (!name) return { ok: false, error: 'no name' };
	const out: ThemeFile = {
		format: 1,
		id,
		name,
		author: plainText(raw.author, schema.authorMax),
		version: plainText(raw.version, schema.versionMax),
		type: {
			display: pick(obj(raw.type).display, schema.type.display),
			ui: pick(obj(raw.type).ui, schema.type.ui),
			weight: Math.round(num(obj(raw.type).weight, schema.type.weight) / 100) * 100,
			uppercase: bool(obj(raw.type).uppercase, schema.type.uppercase),
			tracking: Math.round(num(obj(raw.type).tracking, schema.type.tracking) * 1000) / 1000
		},
		shape: {
			radius: Math.round(num(obj(raw.shape).radius, schema.shape.radius)),
			border: Math.round(num(obj(raw.shape).border, schema.shape.border)),
			shadow: pick(obj(raw.shape).shadow, schema.shape.shadow)
		},
		effects: {
			glass: bool(obj(raw.effects).glass, schema.effects.glass),
			glow: bool(obj(raw.effects).glow, schema.effects.glow),
			pattern: pick(obj(raw.effects).pattern, schema.effects.pattern),
			motion: pick(obj(raw.effects).motion, schema.effects.motion)
		}
	};
	const nudged: Nudge[] = [];
	for (const mode of ['light', 'dark'] as Mode[]) {
		if (!isObj(raw[mode])) continue;
		out[mode] = palette(raw[mode] as Record<string, unknown>, mode, nudged);
	}
	if (!out.light && !out.dark) return { ok: false, error: 'no colours' };
	return { ok: true, theme: out, nudged };
}

/** Reads a CSS colour written as hex, rgb() or hsl(); anything else is null. */
export function parseColour(s: unknown): Rgba | null {
	if (typeof s !== 'string' || s.length > 48) return null;
	const v = s.trim().toLowerCase();
	let m = /^#([0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})$/.exec(v);
	if (m) {
		let h = m[1];
		if (h.length <= 4) h = [...h].map((c) => c + c).join('');
		const n = (i: number) => parseInt(h.slice(i, i + 2), 16);
		return [n(0), n(2), n(4), h.length === 8 ? n(6) / 255 : 1];
	}
	m = /^(rgba?|hsla?)\(([^()]*)\)$/.exec(v);
	if (!m) return null;
	const parts = m[2].trim().split(/\s*[,/]\s*|\s+/);
	if (parts.length !== 3 && parts.length !== 4) return null;
	const nums = parts.map((p) => /^-?(\d+\.?\d*|\.\d+)(%|deg)?$/.test(p));
	if (nums.includes(false)) return null;
	const val = (p: string, scale: number) => (p.endsWith('%') ? (parseFloat(p) / 100) * scale : parseFloat(p));
	const a = parts.length === 4 ? clamp(val(parts[3], 1), 0, 1) : 1;
	if (m[1].startsWith('rgb')) return [clamp(val(parts[0], 255), 0, 255), clamp(val(parts[1], 255), 0, 255), clamp(val(parts[2], 255), 0, 255), a].map((x, i) => (i < 3 ? Math.round(x) : x)) as Rgba;
	const h = parseFloat(parts[0]);
	const [r, g, b] = hslRgb([((h % 360) + 360) % 360, clamp(val(parts[1], 1), 0, 1), clamp(val(parts[2], 1), 0, 1)]);
	return [Math.round(r), Math.round(g), Math.round(b), a];
}

/** Writes a colour the one way the app keeps it: #rrggbb, or rgb(r g b / n%) when see-through. */
export function formatColour([r, g, b, a]: Rgba): string {
	if (a >= 1) return '#' + [r, g, b].map((v) => v.toString(16).padStart(2, '0')).join('');
	return `rgb(${r} ${g} ${b} / ${Math.round(a * 100)}%)`;
}

/** The WCAG contrast of two opaque colours. */
export function contrast(a: Rgba | number[], b: Rgba | number[]): number {
	const x = lum(a), y = lum(b);
	return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
}

/** Lightens or darkens fg (over bgs[0]) in 1% lightness steps until it reaches min on every bg. */
export function nudge(fg: Rgba, bgs: Rgba[], min: number): Rgba {
	const lighter = lum(bgs[0]) < 0.18;
	let c = fg;
	const [h, s, l0] = rgbHsl(over(fg, bgs[0]));
	for (let i = 1; i <= 100 && !bgs.every((b) => contrast(over(c, b), b) >= min); i++) {
		const l = clamp(l0 + (lighter ? i : -i) / 100, 0, 1);
		const [r, g, b] = hslRgb([h, s, l]);
		c = [Math.round(r), Math.round(g), Math.round(b), 1];
	}
	return c;
}

export function rgbHsl([r, g, b]: number[]): [number, number, number] {
	const R = r / 255, G = g / 255, B = b / 255;
	const max = Math.max(R, G, B), min = Math.min(R, G, B);
	const l = (max + min) / 2;
	if (max === min) return [0, 0, l];
	const d = max - min;
	const s = l > 0.5 ? d / (2 - max - min) : d / (max + min);
	const h = max === R ? (G - B) / d + (G < B ? 6 : 0) : max === G ? (B - R) / d + 2 : (R - G) / d + 4;
	return [h * 60, s, l];
}

export function hslRgb([h, s, l]: [number, number, number]): [number, number, number] {
	const k = (n: number) => (n + h / 30) % 12;
	const a = s * Math.min(l, 1 - l);
	const f = (n: number) => l - a * Math.max(-1, Math.min(k(n) - 3, 9 - k(n), 1));
	return [f(0) * 255, f(8) * 255, f(4) * 255];
}

function palette(raw: Record<string, unknown>, mode: Mode, nudged: Nudge[]): Palette {
	const base = (BUILT_IN[0] as ThemeFile)[mode] as Palette;
	const out: Palette = {};
	const parsed: Record<string, Rgba> = {};
	for (const key of schema.palette) {
		let c = parseColour(raw[key]);
		if (!c) {
			c = parseColour(base[key]) as Rgba;
			if (raw[key] !== undefined) nudged.push({ mode, key, from: String(raw[key]).slice(0, 48), to: base[key] });
		}
		parsed[key] = c;
	}
	// Backgrounds are read as solid: a see-through page colour would show whatever is behind the app.
	for (const key of schema.readOn) parsed[key] = [...parsed[key].slice(0, 3), 1] as Rgba;
	const bgs = schema.readOn.map((k) => parsed[k]);
	for (const key of schema.mustRead) {
		const fixed = nudge(parsed[key], bgs, schema.minContrast);
		if (fixed !== parsed[key]) nudged.push({ mode, key, from: formatColour(parsed[key]), to: formatColour(fixed) });
		parsed[key] = fixed;
	}
	for (const key of schema.palette) out[key] = formatColour(parsed[key]);
	return out;
}

function over([r, g, b, a]: Rgba, bg: Rgba): Rgba {
	if (a >= 1) return [r, g, b, 1];
	return [Math.round(r * a + bg[0] * (1 - a)), Math.round(g * a + bg[1] * (1 - a)), Math.round(b * a + bg[2] * (1 - a)), 1];
}

function lum([r, g, b]: Rgba | number[]): number {
	const f = (v: number) => {
		const c = v / 255;
		return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
	};
	return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
}

function plainText(v: unknown, max: number): string {
	if (typeof v !== 'string') return '';
	// Control and hidden format characters never reach the page.
	return [...v.replace(/[\p{Cc}\p{Cf}<>]/gu, '').trim()].slice(0, max).join('').trim();
}

function pick(v: unknown, list: string[]): string {
	return typeof v === 'string' && list.includes(v) ? v : list[0];
}

function num(v: unknown, [lo, hi, def]: number[]): number {
	return typeof v === 'number' && Number.isFinite(v) ? clamp(v, lo, hi) : def;
}

function bool(v: unknown, def: boolean): boolean {
	return typeof v === 'boolean' ? v : def;
}

function obj(v: unknown): Record<string, unknown> {
	return isObj(v) ? v : {};
}

function isObj(v: unknown): v is Record<string, unknown> {
	return typeof v === 'object' && v !== null && !Array.isArray(v);
}

function clamp(v: number, lo: number, hi: number): number {
	return Math.min(hi, Math.max(lo, v));
}
