// The look: a theme (HolyArrs by default) shown light, dark or following the system. The first paint reads the same key in app.html, so the page never flashes the wrong colours. `value` is always the mode in use; `choice` is what the person picked.

import { BUILT_IN, checkTheme, type ThemeFile } from './theme-file.ts';
import { applyPainted, paint, pickMode, type Painted } from './theme-apply.ts';

export type Theme = 'light' | 'dark';
export type ThemeChoice = Theme | 'system';

/** What a person picked; saved on the account, or on this device only. */
export interface ThemePick {
	id: string;
	mode: ThemeChoice;
	accent: string;
	colourBlind: boolean;
}

/** What first paint reads (app.html): the pick plus the CSS values ready to set. */
export interface StoredTheme extends Painted {
	id: string;
	mode: ThemeChoice;
	accent?: string;
	colourBlind?: boolean;
	deviceOnly?: boolean;
}

export const KEY_V2 = 'holyarrs-theme-v2';
const KEY = 'holyarrs-theme';

const initial = typeof document === 'undefined' ? null : stored();

export const theme = $state<{ value: Theme; choice: ThemeChoice; id: string; accent: string; colourBlind: boolean; deviceOnly: boolean }>({
	value: current(),
	choice: initial?.mode ?? (typeof document === 'undefined' ? 'system' : storedChoice()),
	id: initial?.id ?? 'holyarrs',
	accent: initial?.accent ?? '',
	colourBlind: initial?.colourBlind ?? false,
	deviceOnly: initial?.deviceOnly ?? false
});

// Themes the person made, found by id; built-ins are always known.
const known = new Map<string, ThemeFile>();

/** Light, dark or system for the theme in use. */
export function setTheme(t: ThemeChoice) {
	theme.choice = t;
	show();
}

/** Switches theme, accent or colour-blind status colours. A theme file that is not built in comes along so it can be shown. */
export function setThemePick(p: Partial<ThemePick> & { file?: unknown; deviceOnly?: boolean }) {
	if (p.file !== undefined) {
		const c = checkTheme(p.file);
		if (c.ok) known.set(c.theme.id, c.theme);
	}
	if (p.id !== undefined) theme.id = p.id;
	if (p.mode !== undefined) theme.choice = p.mode;
	if (p.accent !== undefined) theme.accent = /^#[0-9a-f]{6}$/i.test(p.accent) ? p.accent.toLowerCase() : '';
	if (p.colourBlind !== undefined) theme.colourBlind = p.colourBlind;
	if (p.deviceOnly !== undefined) theme.deviceOnly = p.deviceOnly;
	show();
}

/** The account's saved pick, after sign-in. A device-only pick on this device wins. */
export function useAccountPick(p: ThemePick | null | undefined, file?: unknown) {
	if (!p || theme.deviceOnly) return;
	setThemePick({ ...p, file });
}

/** The pick as the account keeps it. */
export function currentPick(): ThemePick {
	return { id: theme.id, mode: theme.choice, accent: theme.accent, colourBlind: theme.colourBlind };
}

/** The theme file in use: a built-in, one passed to setThemePick, or HolyArrs when unknown. */
export function activeTheme(): ThemeFile {
	return BUILT_IN.find((t) => t.id === theme.id) ?? known.get(theme.id) ?? BUILT_IN[0];
}

// Follow the system while the person has not picked light or dark.
if (typeof matchMedia !== 'undefined') {
	try {
		matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => {
			if (theme.choice === 'system') show();
		});
	} catch {
		// Old browsers without addEventListener on media queries keep the first answer.
	}
}

function show() {
	const t = activeTheme();
	const p = paint(t, { accent: theme.accent || undefined, colourBlind: theme.colourBlind });
	const mode = pickMode(t, theme.choice, systemTheme());
	theme.value = mode;
	if (typeof document !== 'undefined') applyPainted(document.documentElement, p, mode);
	const keep: StoredTheme = { id: t.id, mode: theme.choice, ...p };
	if (theme.accent) keep.accent = theme.accent;
	if (theme.colourBlind) keep.colourBlind = true;
	if (theme.deviceOnly) keep.deviceOnly = true;
	try {
		localStorage.setItem(KEY_V2, JSON.stringify(keep));
		// Older builds (a rollback) still read the plain mode.
		if (theme.choice === 'system') localStorage.removeItem(KEY);
		else localStorage.setItem(KEY, theme.choice);
	} catch {
		// Private windows may refuse storage; the choice then lasts this visit.
	}
}

function systemTheme(): Theme {
	if (typeof matchMedia === 'undefined') return 'light';
	return matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
}

function stored(): StoredTheme | null {
	try {
		const v = JSON.parse(localStorage.getItem(KEY_V2) || 'null');
		if (v && typeof v.id === 'string' && (v.mode === 'light' || v.mode === 'dark' || v.mode === 'system')) return v;
	} catch {
		// A broken copy is dropped; the old key or the default takes over.
	}
	return null;
}

function storedChoice(): ThemeChoice {
	try {
		const t = localStorage.getItem(KEY);
		return t === 'light' || t === 'dark' ? t : 'system';
	} catch {
		return 'system';
	}
}

function current(): Theme {
	if (typeof document === 'undefined') return 'light';
	return document.documentElement.dataset.theme === 'dark' ? 'dark' : 'light';
}
