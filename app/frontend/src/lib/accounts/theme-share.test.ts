import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { BUILT_IN, contrast, parseColour } from './theme-file.ts';
import { paint } from './theme-apply.ts';
import { readShared, SHARE_PREFIX, themeFileText, toShareCode } from './theme-share.ts';

async function codeOf(text: string): Promise<string> {
	const cs = new CompressionStream('deflate-raw');
	const out = await new Response(new Blob([text]).stream().pipeThrough(cs)).arrayBuffer();
	return SHARE_PREFIX + Buffer.from(out).toString('base64url');
}

describe('share codes', () => {
	it('round-trips every built-in theme and stays short enough for a chat message', async () => {
		for (const t of BUILT_IN) {
			const code = await toShareCode(t);
			expect(code.startsWith(SHARE_PREFIX)).toBe(true);
			expect(code).toMatch(/^ha-theme:[A-Za-z0-9_-]+$/);
			expect(code.length, t.id).toBeLessThan(1400);
			const back = await readShared(code);
			expect(back.ok && back.theme).toEqual(t);
		}
	});

	it('reads a pasted .json file and pasted JSON the same way', async () => {
		const t = BUILT_IN[2];
		const a = await readShared(themeFileText(t));
		const b = await readShared('  ' + JSON.stringify(t) + '\n');
		expect(a.ok && a.theme).toEqual(t);
		expect(b.ok && b.theme).toEqual(t);
	});

	it('turns away broken codes and a code that unpacks to more than 8 KB', async () => {
		expect((await readShared('ha-theme:!!!')).ok).toBe(false);
		expect((await readShared('ha-theme:AAAA')).ok).toBe(false);
		const bomb = await codeOf(JSON.stringify({ ...BUILT_IN[0], name: 'x', pad: ' '.repeat(200_000) }));
		const r = await readShared(bomb);
		expect(r).toEqual({ ok: false, error: 'too big' });
	});
});

describe('importing hostile theme JSON', () => {
	it('drops code, addresses and unknown keys, and keeps only clean values', async () => {
		const hostile = {
			...BUILT_IN[0],
			id: 'evil',
			name: '<img src=x onerror=alert(1)>Evil',
			__proto__: { polluted: true },
			css: 'body{display:none}',
			light: { ...BUILT_IN[0].light, bg: 'url(https://example.com/x.png)', accent: 'expression(alert(1))', text: 'red;}body{display:none' },
			type: { display: 'Comic Sans; src:url(x)', ui: 'geist', weight: 1e9, uppercase: 'yes', tracking: -9 },
			shape: { radius: -50, border: 99, shadow: 'inset 0 0 9999px red' },
			effects: { glass: 1, glow: true, pattern: 'url(x)', motion: 'fast' }
		};
		const r = await readShared(await codeOf(JSON.stringify(hostile)));
		expect(r.ok).toBe(true);
		if (!r.ok) return;
		const text = JSON.stringify(r.theme);
		expect(text).not.toMatch(/url\(|expression|<|>|;|css|polluted/);
		expect(r.theme.name).toBe('img src=x onerror=alert(1)Evil');
		expect(r.theme.light!.bg).toBe(BUILT_IN[0].light!.bg);
		expect(r.theme.type).toEqual({ display: 'geist', ui: 'geist', weight: 900, uppercase: false, tracking: -0.05 });
		expect(r.theme.shape).toEqual({ radius: 0, border: 2, shadow: 'soft', controls: 'modern' });
		expect(r.theme.effects).toEqual({ glass: false, glow: true, pattern: 'none', motion: 'normal', particles: 'none', amount: 50, logo: 'none' });
		expect(r.nudged.map((n) => n.key)).toEqual(expect.arrayContaining(['bg', 'accent', 'text']));
	});

	it('refuses things that are not a theme', async () => {
		for (const bad of ['', 'null', '[]', '"x"', '{"id":"Bad Id!","name":"x","light":{}}', '{"id":"ok","name":"","light":{}}', '{"id":"ok","name":"x"}']) {
			expect((await readShared(bad)).ok, bad).toBe(false);
		}
	});
});

describe('accent colour', () => {
	it('derives the fills and a readable accent text from any hex', () => {
		const t = BUILT_IN[0];
		for (const accent of ['#ffff00', '#0a0a0a', '#2f6bff']) {
			for (const mode of ['light', 'dark'] as const) {
				const v = paint(t, { accent }).vars[mode]!;
				expect(v['--accent']).toBe(accent);
				expect(v['--accent-fill']).toContain(accent);
				const text = parseColour(v['--accent-text'])!;
				for (const bg of [v['--bg'], v['--surface-1']]) expect(contrast(text, parseColour(bg)!)).toBeGreaterThanOrEqual(4.5);
			}
		}
	});

	it('leaves HolyArrs untouched without an accent, and sets shape and title switches for Retro', () => {
		expect(paint(BUILT_IN[0])).toEqual({ vars: { light: {}, dark: {} }, flags: {} });
		const retro = paint(BUILT_IN.find((t) => t.id === 'retro')!);
		expect(retro.flags).toEqual({ shadow: 'hard', border: '1', controls: 'classic' });
		expect(retro.vars.light!['--font-title']).toContain('Georgia');
		expect(retro.vars.light!['--title-tracking']).toBe('0em');
		expect(retro.vars.light!['--radius-scale']).toBe('0');
		const matrix = paint(BUILT_IN.find((t) => t.id === 'matrix')!);
		expect(matrix.flags).toMatchObject({ glow: '', particles: 'code' });
	});
});

describe('theme store', () => {
	beforeEach(() => {
		const store: Record<string, string> = {};
		const root = { dataset: {} as Record<string, string>, style: Object.assign([] as string[], { setProperty: () => {}, removeProperty: () => {} }), ownerDocument: { querySelector: () => null } };
		vi.stubGlobal('document', { documentElement: root, addEventListener: () => {} });
		vi.stubGlobal('localStorage', { getItem: (k: string) => store[k] ?? null, setItem: (k: string, v: string) => (store[k] = v), removeItem: (k: string) => delete store[k] });
		vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener: () => {} }));
		vi.resetModules();
	});
	afterEach(() => vi.unstubAllGlobals());

	it('drops a kept pick of a removed built-in, so the account pick or the server default shows', async () => {
		localStorage.setItem('holyarrs-theme-v2', JSON.stringify({ id: 'sakura', mode: 'dark', colourBlind: true, vars: {}, flags: {} }));
		const s = await import('./theme.svelte.ts');
		expect(s.theme.id).toBe('holyarrs');
		expect(s.theme.choice).toBe('dark');
		expect(s.theme.colourBlind).toBe(true);
		expect(s.activeTheme().id).toBe('holyarrs');
		s.useSigninTheme({ id: 'ocean', mode: 'light' });
		expect(s.theme.id).toBe('ocean');
		expect(s.theme.choice).toBe('dark');
	});

	it('switches, keeps the last three used and gives back the pick before for Undo', async () => {
		const s = await import('./theme.svelte.ts');
		for (const id of ['matrix', 'retro', 'ocean', 'christmas']) s.switchTheme({ id });
		expect(s.recentThemes()).toEqual(['christmas', 'ocean', 'retro']);
		const before = s.switchTheme({ id: 'matrix', mode: 'dark' });
		expect(before).toMatchObject({ id: 'christmas', mode: 'system' });
		expect(document.documentElement.dataset.theme).toBe('dark');
		expect(JSON.parse(localStorage.getItem(s.KEY_V2)!)).toMatchObject({ id: 'matrix', mode: 'dark' });
		s.switchTheme(before);
		expect(s.theme.id).toBe('christmas');
	});

	it('shows a poster colour as the accent without keeping it for the next load', async () => {
		const s = await import('./theme.svelte.ts');
		s.setThemePick({ id: 'matrix', posterAccent: true });
		s.setPosterColour('#12ab34');
		const kept = JSON.parse(localStorage.getItem(s.KEY_V2)!);
		expect(kept.posterAccent).toBe(true);
		expect(JSON.stringify(kept.vars)).not.toContain('#12ab34');
	});

	it('keeps an own theme with the copy, so a reload can show it before the server answers', async () => {
		const s = await import('./theme.svelte.ts');
		const own = { ...BUILT_IN[2], id: 'my-neon', name: 'My neon' };
		s.setThemePick({ id: 'my-neon', mine: 7, file: own });
		const kept = JSON.parse(localStorage.getItem(s.KEY_V2)!);
		expect(kept).toMatchObject({ id: 'my-neon', mine: 7 });
		expect(kept.file.name).toBe('My neon');
		vi.resetModules();
		const again = await import('./theme.svelte.ts');
		expect(again.activeTheme().name).toBe('My neon');
	});
});
