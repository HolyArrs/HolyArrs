// Turns a checked theme into CSS values for <html>. The base mode still sets data-theme, so every fixed colour that is right for light or dark stays right; a theme only swaps the palette inside that mode.

import { SCHEMA, formatColour, nudge, parseColour, type Mode, type ThemeFile } from './theme-file.ts';

export interface ApplyOptions {
	/** Any #rrggbb on top of the theme. */
	accent?: string;
	/** Status colours people with colour blindness can tell apart. */
	colourBlind?: boolean;
}

/** What first paint needs: CSS values per mode and the <html> switches. */
export interface Painted {
	vars: Partial<Record<Mode, Record<string, string>>>;
	flags: Record<string, string>;
}

// Blue, yellow, vermillion and purple stay apart for the common kinds of colour blindness.
const COLOUR_BLIND: Record<Mode, Record<string, string>> = {
	light: { ok: '#0063a6', wait: '#8a6d00', fail: '#b34700', info: '#9a3d78' },
	dark: { ok: '#56b4e9', wait: '#f0e442', fail: '#ff8c42', info: '#e19ccb' }
};

/** Every <html> switch a theme may set; app.html allows only these. */
export const FLAGS = ['glass', 'glow', 'pattern', 'themeMotion', 'colourBlind', 'shadow', 'border', 'titleCase'];

const FONTS: Record<string, string> = {
	geist: "'Geist Variable', 'Geist', -apple-system, BlinkMacSystemFont, ui-sans-serif, system-ui, sans-serif",
	anton: "'Anton', Impact, 'Arial Narrow', sans-serif",
	system: "-apple-system, BlinkMacSystemFont, 'Segoe UI', ui-sans-serif, system-ui, sans-serif"
};

/** The modes a theme has; "system" works only when it has both. */
export function themeModes(t: ThemeFile): Mode[] {
	return (['light', 'dark'] as Mode[]).filter((m) => t[m]);
}

/** CSS values and switches for a theme. HolyArrs without overrides sets no palette values: tokens.css already is that look. */
export function paint(t: ThemeFile, o: ApplyOptions = {}): Painted {
	const plain = t.id === 'holyarrs' && !o.accent && !o.colourBlind;
	const vars: Painted['vars'] = {};
	for (const mode of themeModes(t)) {
		vars[mode] = plain ? {} : modeVars(t, mode, o);
	}
	const shared: Record<string, string> = {};
	if (!plain) {
		// The display font is for page titles only (--t-large-title, --t-title1); cards, buttons and text over art keep the UI font.
		shared['--font-title'] = FONTS[t.type.display] ?? FONTS.geist;
		shared['--font-ui'] = FONTS[t.type.ui] ?? FONTS.geist;
		shared['--radius-scale'] = String(Math.round((t.shape.radius / 12) * 1000) / 1000);
		shared['--border-w'] = `${t.shape.border}px`;
		shared['--shadow-style'] = t.shape.shadow;
		shared['--title-weight'] = String(t.type.weight);
		shared['--title-case'] = t.type.uppercase ? 'uppercase' : 'none';
		// Anton is tall and tight: its titles always get a little air.
		shared['--title-tracking'] = `${t.type.display === 'anton' ? 0.02 : t.type.tracking}em`;
	}
	for (const mode of themeModes(t)) Object.assign(vars[mode]!, shared);
	const flags: Record<string, string> = {};
	if (t.effects.glass) flags.glass = '';
	if (t.effects.glow) flags.glow = '';
	if (t.effects.pattern !== 'none') flags.pattern = t.effects.pattern;
	if (t.effects.motion !== 'normal') flags.themeMotion = t.effects.motion;
	if (t.shape.shadow !== 'soft') flags.shadow = t.shape.shadow;
	if (t.shape.border > 1) flags.border = String(t.shape.border);
	if (t.type.uppercase) flags.titleCase = '';
	if (o.colourBlind) flags.colourBlind = '';
	return { vars, flags };
}

/** The mode to show: the person's pick when the theme has it, else the theme's own. */
export function pickMode(t: ThemeFile, choice: Mode | 'system', system: Mode): Mode {
	const has = themeModes(t);
	const want = choice === 'system' ? system : choice;
	return has.includes(want) ? want : has[0];
}

/** Puts painted values on an element (the page root). Old values from another theme are cleared first. */
export function applyPainted(el: HTMLElement, p: Painted, mode: Mode) {
	for (const name of [...el.style]) if (name.startsWith('--')) el.style.removeProperty(name);
	for (const [k, v] of Object.entries(p.vars[mode] ?? {})) el.style.setProperty(k, v);
	el.dataset.theme = mode;
	for (const k of FLAGS) delete el.dataset[k];
	for (const [k, v] of Object.entries(p.flags)) el.dataset[k] = v;
	const meta = el.ownerDocument.querySelector('meta[name=theme-color]');
	const bg = p.vars[mode]?.['--bg'] ?? (mode === 'dark' ? '#0b0b0c' : '#ffffff');
	if (meta) meta.setAttribute('content', bg);
}

function modeVars(t: ThemeFile, mode: Mode, o: ApplyOptions): Record<string, string> {
	const pal = { ...t[mode]! };
	if (o.colourBlind) Object.assign(pal, COLOUR_BLIND[mode]);
	const bgs = SCHEMA.readOn.map((k) => parseColour(pal[k])!);
	const accent = o.accent ? parseColour(o.accent) : null;
	if (accent && accent[3] === 1) {
		pal.accent = formatColour(accent);
		pal['accent-text'] = formatColour(nudge(accent, bgs, SCHEMA.minContrast));
	}
	const out: Record<string, string> = {};
	for (const k of SCHEMA.palette) out[`--${k}`] = pal[k];
	const soft = mode === 'dark' ? 16 : 10;
	out['--accent-soft'] = `color-mix(in srgb, ${pal.accent} ${soft}%, transparent)`;
	out['--accent-fill'] = `color-mix(in srgb, ${pal.accent} 88%, #000)`;
	out['--accent-fill-hover'] = `color-mix(in srgb, ${pal.accent} 82%, #000)`;
	out['--sidebar-solid'] = mode === 'dark' ? pal['surface-1'] : pal['surface-2'];
	out['--sidebar-bg'] = `color-mix(in srgb, ${out['--sidebar-solid']} 86%, transparent)`;
	for (const k of ['ok', 'wait', 'fail', 'info']) {
		out[`--${k}-text`] = formatColour(nudge(parseColour(pal[k])!, bgs, SCHEMA.minContrast));
	}
	return out;
}
