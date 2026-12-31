import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'svelte/server';

const pushed: { text: string; tone: string; body?: string }[] = [];
vi.mock('#lib/core/toasts.svelte.ts', () => ({ toasts: { push: (text: string, tone: string, o: { body?: string } = {}) => void pushed.push({ text, tone, body: o.body }) } }));

import { createPicked, sayOutcomes } from './pick-several.svelte.ts';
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
	beforeEach(() => void (pushed.length = 0));

	it('says nothing when all went through', () => {
		sayOutcomes('approve', []);
		expect(pushed).toEqual([]);
	});

	it('names one with its reason', () => {
		sayOutcomes('turn_down', [{ name: 'Dune', end: { how: 'refused', why: 'Try again.' } }]);
		expect(pushed).toEqual([{ text: "Couldn't decline Dune", tone: 'fail', body: 'Try again.' }]);
	});

	it('names several in one message, by reason', () => {
		sayOutcomes('approve', [
			{ name: 'Dune', end: { how: 'refused', why: 'No folder.' } },
			{ name: 'Heat', end: { how: 'refused', why: 'Try again.' } },
			{ name: 'Alien', end: { how: 'refused', why: 'No folder.' } }
		]);
		expect(pushed).toEqual([{ text: "Couldn't approve 3 requests", tone: 'fail', body: 'Dune, Alien: No folder. Heat: Try again.' }]);
	});

	it('says apart which ones someone else answered first', () => {
		sayOutcomes('approve', [
			{ name: 'Dune', end: { how: 'taken' } },
			{ name: 'Heat', end: { how: 'refused', why: 'Try again.' } },
			{ name: 'Alien', end: { how: 'taken' } }
		]);
		expect(pushed).toEqual([
			{ text: "Couldn't approve Heat", tone: 'fail', body: 'Try again.' },
			{ text: '2 requests already answered', tone: 'info', body: 'Dune, Alien' }
		]);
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
