import { describe, expect, it } from 'vitest';
import { handOn, permCovered, permNeeds, tickPerm } from './perm-ticks.ts';
import type { Perm } from '../core/session.svelte.ts';

describe('handOn', () => {
	it('keeps what they hold, and the parts of Request titles they hold where the list has it whole', () => {
		const holds = (...p: Perm[]) => (x: Perm) => p.includes(x);
		expect(handOn(['ask', 'auto_approve'], holds('ask', 'ask_movies', 'ask_shows', 'auto_approve'))).toEqual(['ask', 'auto_approve']);
		expect(handOn(['ask', 'auto_approve'], holds('ask_movies'))).toEqual(['ask_movies']);
		expect(handOn(['ask_shows'], holds('ask_movies'))).toEqual([]);
	});
});

describe('tickPerm', () => {
	it('ticks a plain permission on its own', () => {
		expect(tickPerm(['ask'], 'ask_four_k', true)).toEqual(['ask', 'ask_four_k']);
		expect(tickPerm(['ask', 'ask_four_k'], 'ask_four_k', true)).toEqual(['ask', 'ask_four_k']);
	});
	it('4K auto-approve brings Request 4K and auto-approve with it', () => {
		expect(tickPerm(['ask'], 'auto_approve_four_k', true).sort()).toEqual(['ask', 'ask_four_k', 'auto_approve', 'auto_approve_four_k', 'auto_approve_shows']);
	});
	it('unticking Request 4K or auto-approve drops 4K auto-approve', () => {
		const all = ['ask', 'ask_four_k', 'auto_approve', 'auto_approve_four_k'] as const;
		expect(tickPerm([...all], 'ask_four_k', false)).toEqual(['ask', 'auto_approve']);
		expect(tickPerm([...all], 'auto_approve', false)).toEqual(['ask', 'ask_four_k']);
	});
});

describe('the parts of Request titles', () => {
	it('ticking Request titles drops the parts it covers', () => {
		expect(tickPerm(['ask_movies', 'ask_four_k'], 'ask', true)).toEqual(['ask_four_k', 'ask']);
	});
	it('a part ticks and unticks on its own', () => {
		expect(tickPerm(['ask_movies'], 'ask_shows', true)).toEqual(['ask_movies', 'ask_shows']);
		expect(tickPerm(['ask_movies', 'ask_shows'], 'ask_movies', false)).toEqual(['ask_shows']);
	});
	it('only the parts are covered, and only by Request titles', () => {
		expect(permCovered(['ask'], 'ask_movies')).toBe(true);
		expect(permCovered(['ask'], 'ask_shows')).toBe(true);
		expect(permCovered(['ask'], 'ask_four_k')).toBe(false);
		expect(permCovered(['ask_movies'], 'ask_shows')).toBe(false);
		expect(permCovered(['ask_movies'], 'ask_movies')).toBe(false);
	});
});

describe('permNeeds', () => {
	it('names what 4K auto-approve still needs, in screen order', () => {
		expect(permNeeds(['ask'], 'auto_approve_four_k')).toEqual(['ask_four_k', 'auto_approve', 'auto_approve_shows']);
		expect(permNeeds(['ask', 'auto_approve'], 'auto_approve_four_k')).toEqual(['ask_four_k']);
		expect(permNeeds(['ask', 'ask_four_k'], 'auto_approve_four_k')).toEqual(['auto_approve', 'auto_approve_shows']);
		expect(permNeeds(['ask', 'ask_four_k', 'auto_approve'], 'auto_approve_four_k')).toEqual([]);
	});
	it('other permissions need nothing', () => {
		expect(permNeeds([], 'ask_four_k')).toEqual([]);
		expect(permNeeds([], 'auto_approve')).toEqual([]);
	});
});
