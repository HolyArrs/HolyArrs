import { describe, expect, it } from 'vitest';
import { feedCategoriesLine } from './categories.ts';

// The marks that keep a number and its name together in right-to-left text.
const plain = (s: string) => s.replace(/[\u2066-\u2069\u200e\u200f]/g, '');

describe('the categories in a saved feed address', () => {
	it('names the shared ones and shows the others as numbers', () => {
		expect(plain(feedCategoriesLine({ feed_categories: [5040, 2045, 7020, 100012] }, { format: 'rss' }))).toBe(
			'Categories in the saved address: 5040 TV/HD, 2045 Movies/UHD, 7020, 100012'
		);
	});

	it('says nothing without categories or on another kind of feed', () => {
		expect(feedCategoriesLine({}, { format: 'rss' })).toBe('');
		expect(feedCategoriesLine({ feed_categories: [] }, { format: 'rss' })).toBe('');
		expect(feedCategoriesLine({ feed_categories: [5040] }, { format: 'newznab' })).toBe('');
	});
});
