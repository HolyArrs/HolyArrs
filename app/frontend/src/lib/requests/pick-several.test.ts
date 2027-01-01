import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'svelte/server';

type Said = { text: string; tone: string; body?: string };
const pushed: Said[] = [];
const buttons: (() => void)[] = [];
vi.mock('#lib/core/toasts.svelte.ts', () => ({ toasts: { push: (text: string, tone: string, o: { body?: string; action?: { run: () => void } } = {}) => {
	pushed.push({ text, tone, body: o.body });
	if (o.action) buttons.push(o.action.run);
} } }));

import { byTitle, createPicked, sayOutcomes, type Mode, type Outcome } from './pick-several.svelte.ts';
import RequestsSelectBar from './RequestsSelectBar.svelte';

const row = (id: number, state: 'asked' | 'approved' | 'turned_down' = 'asked') => ({ id, state });

describe('ticking requests', () => {
	it('ticks and unticks one', () => {
		const p = createPicked();
		p.toggle(1);
		expect(p.has(1)).toBe(true);
		p.toggle(1);
		expect(p.has(1)).toBe(false);
	});

	it('ticks every waiting one, never an answered one, and clears them all', () => {
		const p = createPicked();
		p.toggle(1);
		p.all([row(1), row(2), row(3, 'approved')]);
		expect([1, 2, 3].map(p.has)).toEqual([true, true, false]);
		p.clear();
		expect([1, 2, 3].map(p.has)).toEqual([false, false, false]);
	});

	it('answering some keeps the others ticked', () => {
		const p = createPicked();
		p.all([row(1), row(2), row(3)]);
		p.drop([1, 3]);
		expect([1, 2, 3].map(p.has)).toEqual([false, true, false]);
	});
});

describe('requests whose answer was refused', () => {
	it('are ticked again, unless they left the list or were answered', () => {
		const p = createPicked();
		p.again([1, 2, 3], [row(1), row(2, 'turned_down'), row(4)]);
		expect([1, 2, 3, 4].map(p.has)).toEqual([true, false, false, false]);
	});

	it('do not join others ticked since', () => {
		const p = createPicked();
		p.toggle(4);
		p.again([1], [row(1), row(4)]);
		expect([1, 4].map(p.has)).toEqual([false, true]);
	});

	it('are ticked again when the only tick left is on a request that is gone', () => {
		const p = createPicked();
		p.toggle(9);
		p.again([1], [row(1)]);
		expect(p.has(1)).toBe(true);
	});
});

describe('what is said about answers that did not count', () => {
	const open = vi.fn();
	const say = (mode: Mode, list: { name: string; end: Outcome }[]) => sayOutcomes(mode, list.map((x, i) => ({ id: i + 1, ...x })), open);
	beforeEach(() => {
		pushed.length = buttons.length = 0;
		open.mockClear();
	});

	it('says nothing when all went through', () => {
		say('approve', []);
		expect(pushed).toEqual([]);
	});

	it('names one with its reason', () => {
		say('turn_down', [{ name: 'Dune', end: { how: 'refused', why: 'Try again.' } }]);
		expect(pushed).toEqual([{ text: "Couldn't decline Dune", tone: 'fail', body: 'Try again.' }]);
		buttons[0]();
		expect(open).toHaveBeenCalledWith(1);
	});

	it('names several in one message, by reason', () => {
		say('approve', [
			{ name: 'Dune', end: { how: 'refused', why: 'No folder.' } },
			{ name: 'Heat', end: { how: 'refused', why: 'Try again.' } },
			{ name: 'Alien', end: { how: 'refused', why: 'No folder.' } }
		]);
		expect(pushed).toEqual([{ text: "Couldn't approve 3 requests", tone: 'fail', body: 'Dune, Alien: No folder. Heat: Try again.' }]);
	});

	it('says apart which ones someone else answered first', () => {
		say('approve', [
			{ name: 'Dune', end: { how: 'taken' } },
			{ name: 'Heat', end: { how: 'refused', why: 'Try again.' } },
			{ name: 'Alien', end: { how: 'taken' } }
		]);
		expect(pushed).toEqual([
			{ text: "Couldn't approve Heat", tone: 'fail', body: 'Try again.' },
			{ text: '2 requests already answered', tone: 'info', body: 'Dune, Alien' }
		]);
	});

	it('names only a few of many', () => {
		say('approve', Array.from({ length: 200 }, (_, i) => ({ name: `Film ${i + 1}`, end: { how: 'refused', why: 'No folder.' } as const })));
		expect(pushed).toEqual([{ text: "Couldn't approve 200 requests", tone: 'fail', body: 'Film 1, Film 2, Film 3 and 197 more: No folder.' }]);
		buttons[0]();
		expect(open).toHaveBeenCalledWith(undefined);
	});

	it('says in one message which were declined because a streaming service has them', () => {
		const why = 'On your streaming services.';
		say('approve', [
			{ name: 'Dune', end: { how: 'noted', declined: true, why } },
			{ name: 'Heat', end: { how: 'noted', declined: true, why } },
			{ name: 'Alien', end: { how: 'noted', declined: false, why: 'That copy was there.' } }
		]);
		expect(pushed).toEqual([
			{ text: 'Alien approved', tone: 'info', body: 'That copy was there.' },
			{ text: '2 requests declined', tone: 'info', body: `Dune, Heat: ${why}` }
		]);
	});
});

describe('the order answers are sent in', () => {
	it('keeps the requests of one title together, its main copy before 4K', () => {
		const ask = (id: number, tmdb_id: string, four_k = false, kind: 'movie' | 'show' = 'movie', ref = '') => ({ id, tmdb_id, four_k, kind, ref });
		const lists = byTitle([ask(1, '10', true), ask(2, '20'), ask(3, '10'), ask(4, '10', false, 'show'), ask(5, '', false, 'show', 'tvdb:7'), ask(6, '', true, 'show', 'tvdb:7'), ask(7, ''), ask(8, '')]);
		expect(lists.map((same) => same.map((a) => a.id))).toEqual([[3, 1], [2], [4], [5, 6], [7], [8]]);
	});
});

describe('the bar', () => {
	const none = () => {};
	const bar = (n: number, total: number) => render(RequestsSelectBar, { props: { n, total, onall: none, onapprove: none, ondecline: none, onstop: none } }).body.replace(/<!--.*?-->/g, '');

	it('says how many are ticked and what each button takes', () => {
		const body = bar(2, 5);
		expect(body).toContain('aria-label="Selected requests"');
		expect(body).toMatch(/aria-live="polite">2 selected</);
		for (const words of ['Select all 5', 'Decline 2', 'Approve 2']) expect(body).toContain(`>${words}<`);
	});

	it('offers Select none once all are ticked', () => {
		expect(bar(5, 5)).toContain('>Select none<');
	});
});
