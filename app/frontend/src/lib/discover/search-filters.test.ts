import { describe, expect, it } from 'vitest';
import { filterCount, filterQuery, noFilters, readFilters, writeFilters } from './search-filters.ts';

describe('search filters', () => {
	it('reads only sane values from the address', () => {
		const f = readFilters(new URL('http://x/search?yf=1972&yt=99999&rating=7&no=anime,bogus,anime'));
		expect(f).toEqual({ yearFrom: 1972, yearTo: null, minRating: 7, without: ['anime'] });
		expect(readFilters(new URL('http://x/search?rating=7.5&yf=abc'))).toEqual(noFilters());
	});
	it('round-trips through the address and clears unset ones', () => {
		const f = { yearFrom: 1980, yearTo: 1989, minRating: 6, without: ['kids' as const, 'animation' as const] };
		const url = writeFilters(new URL('http://x/search?q=a&rating=9'), f);
		expect(readFilters(url)).toEqual(f);
		expect(writeFilters(url, noFilters()).search).toBe('?q=a');
	});
	it('counts and builds the server query', () => {
		const f = { yearFrom: 1972, yearTo: 1982, minRating: 6, without: ['anime' as const] };
		expect(filterCount(f)).toBe(3);
		expect(filterQuery(f, 'movie')).toBe('&year_from=1972&year_to=1982&min_rating=6&without=anime&kind=movie');
		expect(filterQuery(noFilters(), 'movie')).toBe('');
	});
});
