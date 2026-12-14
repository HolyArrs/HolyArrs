import { describe, expect, it } from 'vitest';
import { readyWords } from './rules-words.ts';

describe('readyWords', () => {
	it('keeps the shipped words for an untouched set', () => {
		expect(readyWords({ name: 'Lossless first', allowed: ['lossy_high', 'lossless', 'lossless_hires'], good_enough_at: 'lossless' })).toEqual({ short: 'Lossless', hint: 'FLAC, MP3 320 until found' });
	});
	it('words Lossless first by its steps once lossless is turned off', () => {
		const w = readyWords({ name: 'Lossless first', allowed: ['lossy_low'], good_enough_at: 'lossy_low' });
		expect(w).toEqual({ edited: true, short: 'Lossy, edited', hint: 'Lossy, under 192 kbps. Good enough at Lossy, under 192 kbps' });
	});
	it('does not call a set Lossy once it takes lossless', () => {
		expect(readyWords({ name: 'Lossy 320 or V0', allowed: ['lossy_high', 'lossless'], good_enough_at: 'lossy_high' })?.short).toBe('Any, edited');
	});
	it('words a changed good enough step too', () => {
		expect(readyWords({ name: 'Any music', allowed: ['lossy_low', 'lossy_mid', 'lossy_high', 'lossless', 'lossless_hires'], good_enough_at: 'lossy_high' })?.hint).toContain('Good enough at Lossy at its best');
	});
	it('is not for your own sets', () => {
		expect(readyWords({ name: 'My set', allowed: [], good_enough_at: '' })).toBeUndefined();
	});
});
