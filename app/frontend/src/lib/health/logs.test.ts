import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { emptyFilter, levelTone, logQuery, pageWords } from './logs.ts';

function rgb(hex: string): [number, number, number] {
	const v = hex.replace('#', '');
	return [parseInt(v.slice(0, 2), 16), parseInt(v.slice(2, 4), 16), parseInt(v.slice(4, 6), 16)];
}
function mix(a: [number, number, number], b: [number, number, number], t: number): [number, number, number] {
	return [a[0] * t + b[0] * (1 - t), a[1] * t + b[1] * (1 - t), a[2] * t + b[2] * (1 - t)];
}
function lum(c: [number, number, number]): number {
	const ch = c.map((x) => {
		const s = x / 255;
		return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
	});
	return 0.2126 * ch[0] + 0.7152 * ch[1] + 0.0722 * ch[2];
}
function contrast(a: [number, number, number], b: [number, number, number]): number {
	const [hi, lo] = [lum(a), lum(b)].sort((x, y) => y - x);
	return (hi + 0.05) / (lo + 0.05);
}

describe('logs', () => {
	it('builds the query from the filled fields only', () => {
		expect(logQuery(emptyFilter())).toBe('limit=100');
		expect(logQuery({ level: 'error', q: ' qbit ', from: '2026-10-01', to: '2026-10-02', offset: 100, limit: 50 })).toBe(
			'level=error&q=qbit&from=2026-10-01&to=2026-10-02&offset=100&limit=50'
		);
	});
	it('colours levels', () => {
		expect(levelTone('error')).toBe('fail');
		expect(levelTone('warning')).toBe('wait');
		expect(levelTone('info')).toBe('');
	});
	it('says which lines are shown', () => {
		expect(pageWords({ total: 0, offset: 0 }, 0)).toBe('No lines match.');
		expect(pageWords({ total: 250, offset: 100 }, 100)).toBe('Lines 101 to 200 of 250, newest first.');
	});
	it('keeps every area tag readable in light and dark themes (WCAG AA)', () => {
		const src = readFileSync(new URL('./LogsView.svelte', import.meta.url), 'utf8');
		const colors = [...src.matchAll(/#[0-9a-f]{6}/gi)].map((m) => m[0]).slice(0, 8);
		expect(colors).toHaveLength(8);
		const rule = /\.ar\s*\{[^}]*color:\s*color-mix\(in srgb,\s*var\(--c\)\s*(\d+)%,\s*var\(--text\)\)/.exec(src);
		expect(rule, 'area tag color must mix --c with --text for contrast').not.toBeNull();
		const fgMix = Number(rule![1]) / 100;

		const surfaces: Array<[string, [number, number, number], [number, number, number]]> = [
			['light', rgb('#ffffff'), rgb('#1d1d1f')],
			['light-hover', rgb('#f2f2f4'), rgb('#1d1d1f')],
			['dark', mix(rgb('#161618'), rgb('#0b0b0c'), 0.55), rgb('#f5f5f7')],
			['dark-hover', mix(rgb('#1e1e21'), mix(rgb('#161618'), rgb('#0b0b0c'), 0.55), 0.55), rgb('#f5f5f7')]
		];
		for (const hex of colors) {
			const c = rgb(hex);
			for (const [name, base, text] of surfaces) {
				const fg = mix(c, text, fgMix);
				const bg = mix(c, base, 0.14);
				expect(contrast(fg, bg), `${hex} on ${name}`).toBeGreaterThanOrEqual(4.5);
			}
		}
	});
});
