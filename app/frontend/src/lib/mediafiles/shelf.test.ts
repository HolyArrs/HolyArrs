import { describe, expect, it } from 'vitest';
import { shelfKinds } from './shelf.ts';

describe('shelfKinds', () => {
	it('lists Movies, TV shows, Music and Books', () => {
		expect(shelfKinds(() => true, false)).toEqual(['movie', 'show', 'artist', 'book']);
	});
	it('drops parts that are off, and Music and Books for a Kid', () => {
		expect(shelfKinds((p) => p !== 'shows', false)).toEqual(['movie', 'artist', 'book']);
		expect(shelfKinds((p) => p !== 'shows', true)).toEqual(['movie']);
		expect(shelfKinds((p) => p !== 'books', false)).toEqual(['movie', 'show', 'artist']);
		expect(shelfKinds(() => false, false)).toEqual([]);
	});
});
