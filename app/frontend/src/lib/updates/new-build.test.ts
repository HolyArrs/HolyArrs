import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { inTheMiddle, leaveWord, NOT_AGAIN_MS, noteTyping, reloadForNewBuild, takeWord } from './new-build.ts';

let kept: Map<string, string>;
beforeEach(() => {
	kept = new Map();
	vi.stubGlobal('sessionStorage', { getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => kept.set(k, v), removeItem: (k: string) => kept.delete(k) });
});
afterEach(() => vi.unstubAllGlobals());

describe('a page older than the server', () => {
	it('reloads once, not over and over when it keeps getting the old page', () => {
		const reload = vi.fn();
		const at = 1_800_000_000_000;
		expect(reloadForNewBuild(at, reload)).toBe(true);
		expect(reloadForNewBuild(at + 20_000, reload)).toBe(false);
		expect(reloadForNewBuild(at + NOT_AGAIN_MS + 1, reload)).toBe(true);
		expect(reload).toHaveBeenCalledTimes(2);
	});
	it('never reloads without a place to remember it', () => {
		vi.stubGlobal('sessionStorage', undefined);
		const reload = vi.fn();
		expect(reloadForNewBuild(1_800_000_000_000, reload)).toBe(false);
		expect(reload).not.toHaveBeenCalled();
	});

	const doc = (over: Record<string, unknown> = {}, found: unknown = null, media: unknown[] = []) => ({ activeElement: null, fullscreenElement: null, querySelector: () => found, querySelectorAll: () => media, ...over }) as unknown as Document;
	it.each([
		['nothing going on', doc(), false],
		['an empty search field', doc({ activeElement: { tagName: 'INPUT', value: '' } }), false],
		['typing', doc({ activeElement: { tagName: 'TEXTAREA', value: 'a no' } }), true],
		['a dialog or unsaved changes', doc({}, {}), true],
		['a page of a plugin', doc({ activeElement: { tagName: 'IFRAME' } }), true],
		['a video with sound', doc({}, null, [{ paused: false, muted: false }]), true],
		['a silent hero video', doc({}, null, [{ paused: false, muted: true }]), false]
	])('%s', (_name, d, busy) => {
		expect(inTheMiddle(d)).toBe(busy);
	});
});

describe('fields somebody filled in or ticked', () => {
	it('count until they are gone, search fields never', () => {
		let note: (e: unknown) => void = () => {};
		const free = { activeElement: null, fullscreenElement: null, querySelector: () => null, querySelectorAll: () => [] } as unknown as Document;
		vi.stubGlobal('document', { addEventListener: (_: string, f: typeof note) => (note = f), removeEventListener: () => {} });
		const stop = noteTyping();
		const field = (over: object) => ({ tagName: 'INPUT', type: 'text', value: 'x', isConnected: true, getAttribute: () => null, ...over });
		note({ target: field({ type: 'search' }) });
		expect(inTheMiddle(free)).toBe(false);
		const box = field({ type: 'checkbox', value: 'on' });
		note({ target: box });
		expect(inTheMiddle(free)).toBe(true);
		box.isConnected = false;
		expect(inTheMiddle(free)).toBe(false);
		note({ target: field({ tagName: 'TEXTAREA', value: '' }) });
		expect(inTheMiddle(free)).toBe(false);
		stop();
	});
});

describe('the note for after the reload', () => {
	it('is read once', () => {
		leaveWord({ version: '1.4.17', back: false });
		expect(takeWord()).toEqual({ version: '1.4.17', back: false });
		expect(takeWord()).toBeNull();
	});
	it('is not kept for a later update', () => {
		leaveWord({ version: '1.4.15', back: true }, 1_800_000_000_000);
		expect(takeWord(1_800_000_000_000 + 3 * 60_000)).toBeNull();
		expect(kept.size).toBe(0);
	});
	it('ignores anything else', () => {
		kept.set('holyarrs-updated', '{"version":4}');
		expect(takeWord()).toBeNull();
		kept.set('holyarrs-updated', 'no');
		expect(takeWord()).toBeNull();
	});
});
