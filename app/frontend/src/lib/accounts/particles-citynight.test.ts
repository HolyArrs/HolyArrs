import { describe, expect, it } from 'vitest';
import { budget, spawn, step } from './particles.ts';
import { rainLevel } from './particles-citynight.ts';

describe('Cyberpunk rain', () => {
	it('names the amount in words', () => {
		expect([0.2, 0.5, 1, 1.5, 2].map(rainLevel)).toEqual(['drizzle', 'light', 'steady', 'heavy', 'downpour']);
	});

	it('mixes streaks with a few splashes and drops on the glass, and slants the streaks', () => {
		const n = budget('neon', 1920, 1080, 1);
		const ps = Array.from({ length: n }, (_, i) => spawn('neon', 1920, 1080, Math.random, true, i, 1));
		const kinds = ps.map((p) => p.k);
		expect(kinds.filter((k) => k === 2).length).toBeGreaterThan(0);
		expect(kinds.filter((k) => k === 2).length).toBeLessThan(n / 20);
		expect(kinds.filter((k) => k === 1).length).toBeGreaterThan(0);
		const s = ps.find((p) => p.k === 0)!;
		const x = s.x;
		step('neon', s, 0.016, 0, 1920, 1080, Math.random, 0);
		expect(s.x).toBeLessThan(x);
	});

	it('only a few splashes sit in the bottom third', () => {
		const ps = Array.from({ length: 300 }, (_, i) => spawn('neon', 1000, 1000, Math.random, true, i, 1)).filter((p) => p.k === 1);
		expect(ps.every((p) => p.y >= 700)).toBe(true);
	});
});

describe('Christmas snow levels', async () => {
	const { snowLevel, SNOW_LEVEL_AMOUNT } = await import('./snow.ts');
	it('maps the amount to three named levels, Regular being the site default', () => {
		expect([0, 20, 50, 60, 80, 100].map(snowLevel)).toEqual(['barely', 'barely', 'regular', 'regular', 'storm', 'storm']);
		expect(SNOW_LEVEL_AMOUNT.regular).toBe(50);
	});
});
