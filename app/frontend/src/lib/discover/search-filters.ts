// Search's Filters sheet (#1222): years, a lowest rating and kinds of titles left out. They live in the address (yf, yt, rating, no) so Back restores them, and go to the server as year_from, year_to, min_rating and without.
export type LeftOut = 'animation' | 'anime' | 'kids';

export interface SearchFilters {
	yearFrom: number | null;
	yearTo: number | null;
	minRating: number | null;
	without: LeftOut[];
}

export const LEFT_OUT: LeftOut[] = ['animation', 'anime', 'kids'];
export const RATINGS = [6, 7, 8] as const;
const MIN_YEAR = 1870;
const MAX_YEAR = 2100;

export function noFilters(): SearchFilters {
	return { yearFrom: null, yearTo: null, minRating: null, without: [] };
}

function yearOf(v: string | null): number | null {
	const n = Number(v);
	return v && Number.isInteger(n) && n >= MIN_YEAR && n <= MAX_YEAR ? n : null;
}

/** The filters in an address; odd values are dropped. */
export function readFilters(url: { searchParams: { get(k: string): string | null } }): SearchFilters {
	const p = url.searchParams;
	const r = Number(p.get('rating'));
	const without = (p.get('no') ?? '').split(',').filter((x): x is LeftOut => (LEFT_OUT as string[]).includes(x));
	return { yearFrom: yearOf(p.get('yf')), yearTo: yearOf(p.get('yt')), minRating: Number.isInteger(r) && r >= 1 && r <= 10 ? r : null, without: [...new Set(without)] };
}

/** Writes f into url (removing what is unset). */
export function writeFilters(url: URL, f: SearchFilters): URL {
	const set = (k: string, v: string | null) => (v ? url.searchParams.set(k, v) : url.searchParams.delete(k));
	set('yf', f.yearFrom ? String(f.yearFrom) : null);
	set('yt', f.yearTo ? String(f.yearTo) : null);
	set('rating', f.minRating ? String(f.minRating) : null);
	set('no', f.without.length ? f.without.join(',') : null);
	return url;
}

/** How many filters are set, for the button's count. */
export function filterCount(f: SearchFilters): number {
	return (f.yearFrom || f.yearTo ? 1 : 0) + (f.minRating ? 1 : 0) + f.without.length;
}

/** The server's query for the filters; kind narrows to movies or shows. */
export function filterQuery(f: SearchFilters, kind?: string): string {
	const p = new URLSearchParams();
	if (f.yearFrom) p.set('year_from', String(f.yearFrom));
	if (f.yearTo) p.set('year_to', String(f.yearTo));
	if (f.minRating) p.set('min_rating', String(f.minRating));
	if (f.without.length) p.set('without', f.without.join(','));
	if (filterCount(f) && (kind === 'movie' || kind === 'show')) p.set('kind', kind);
	const s = p.toString();
	return s ? `&${s}` : '';
}
