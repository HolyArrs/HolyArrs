// The books of the fake metadata server: details, authors, series, search and
// pictures under /metadata/v1/books/ and /metadata/v1/img/. The routes and
// field names are the ones service_books.go reads; both change together.
// Everything in it is made up.
import { fakeInstallToken } from './ports.mjs';
import { send } from './http.mjs';

/** Letters and digits of any script, without accents. @param {string} s */
const squash = (s) => s.normalize('NFKD').replace(/\p{M}/gu, '').toLowerCase().replace(/[^\p{L}\p{N}]+/gu, '');

/** A day counted from today, for books that are not out yet. @param {number} days */
export const bookDay = (days) => new Date(Date.now() + days * 86_400_000).toISOString().slice(0, 10);

/** A made-up ISBN with a right check digit. @param {number} n */
function isbn(n) {
	const d = `978000${String(n).padStart(6, '0')}`;
	const sum = [...d].reduce((s, c, i) => s + Number(c) * (i % 2 ? 3 : 1), 0);
	return d + String((10 - (sum % 10)) % 10);
}

/** @typedef {{ id: string, format: 'ebook' | 'audiobook' | 'print', published?: string, title?: string, language?: string, publisher: string, isbns?: string[], asins?: string[], pages?: number, narrators?: string[], length_ms?: number, abridged?: boolean, production?: 'one_reader' | 'full_cast' | 'dramatized' }} FakeEdition */
/**
 * @typedef {object} FakeBook
 * @property {string} id
 * @property {string} title
 * @property {string} [subtitle]
 * @property {Record<string, string>} [titles] the title in other languages
 * @property {string} [language] en when left out
 * @property {string} overview
 * @property {string} [published]
 * @property {string[]} authors
 * @property {[id: string, position: string, sort: number, main?: boolean][]} [series]
 * @property {string[]} genres
 * @property {boolean} [adult]
 * @property {string} color
 * @property {[value: number, votes: number]} [rating]
 * @property {Record<string, string>} ids
 * @property {string[]} [mergedFrom] older ids that answer with this book
 * @property {number} [slow] how many asks answer 202 before the details come
 * @property {boolean} [missing] listed by its author, but its details are a 404
 * @property {FakeEdition[]} editions the first of each form is the preferred one
 */

const hour = 3_600_000;

export const fakeAuthors = [
	{ id: 'au-mara-ellwood', name: 'Mara Ellwood', sort_name: 'Ellwood, Mara', other_names: ['M. J. Ellwood'], born: '1971-04-12', color: '#7a5c48', ids: { openlibrary: 'OL900001A', goodreads: '900001' }, overview: 'Mara Ellwood grew up in a lighthouse keeper\'s cottage and writes about islands, tides and the people who stay.' },
	{ id: 'au-tobias-renn', name: 'Tobias Renn', sort_name: 'Renn, Tobias', other_names: [], born: '1984', color: '#48617a', ids: { openlibrary: 'OL900002A' }, overview: 'Tobias Renn writes for the ear first. Several of his stories exist only as audiobooks.' },
	{ id: 'au-ines-calloway', name: 'Ines Calloway', sort_name: 'Calloway, Ines', other_names: [], born: '1920', died: '1986-02', color: '#5a7a48', ids: {}, overview: '' },
	// One word, a name in another script, and nine names on one cover.
	{ id: 'au-quillon', name: 'Quillon', sort_name: 'Quillon', other_names: [], color: '#4a4a6a', ids: {}, overview: '' },
	{ id: 'au-akari', name: '灯村 汐音', sort_name: '灯村 汐音', other_names: ['Akarimura Shione'], color: '#2f5a6b', ids: {}, overview: '' },
	{ id: 'au-salma', name: 'سلمى المنارية', sort_name: 'سلمى المنارية', other_names: ['Salma al-Manariya'], color: '#6b5a2f', ids: {}, overview: '' },
	{ id: 'au-corin-falk', name: 'Corin Falk', sort_name: 'Falk, Corin', other_names: [], born: '1978', color: '#4c5f48', ids: { openlibrary: 'OL900090A' }, overview: 'Corin Falk writes maritime chronicles and navigational histories.' },
	...['Maximiliana Featherstonehaugh-Achterberg', 'Þórdís Ægisdóttir Brimnes', 'Ødger Søndervang', 'Zoë Lanternière-Dubosquet', 'Ezequiel Farolero Ibáñez', 'Wojciech Świetlikowski', 'Nnenna Tidebrook', 'Ann Oar']
		.map((name, i) => ({ id: `au-crew-${i + 1}`, name, sort_name: name, other_names: [], color: '#5a5a5a', ids: {}, overview: '' }))
];

export const fakeBookSeries = [
	{ id: 'se-tidewater-lamps', name: 'The Tidewater Lamps', overview: 'A lamp keeper, a ferryman and an observatory that is under water twice a day.', ids: { goodreads: '900101' } },
	{ id: 'se-northern-shores', name: 'Tales of the Northern Shores', overview: '', ids: {} },
	{ id: 'se-iron-atlas', name: 'The Iron Atlas', overview: 'Charts and instruments kept across three voyages.', ids: { goodreads: '900190' } }
];

/** @type {FakeBook[]} */
export const fakeBooks = [
	// Both forms, two narrations (one with two ASINs), a second series and a translation.
	{
		id: 'bk-salt-lantern', title: 'The Salt Lantern', subtitle: 'A Novel', titles: { de: 'Die Salzlaterne' }, published: '2015-03-10', authors: ['au-mara-ellwood'],
		series: [['se-tidewater-lamps', '1', 1, true], ['se-northern-shores', '2', 2]], genres: ['Fantasy', 'Adventure'], color: '#1f4e5f', rating: [4.2, 1830],
		overview: 'When the lamp on Harrow Point goes out for the first time in a century, Wren Adair rows out to light it and finds the keeper gone.\n\nThe tide does not wait for her to come back.',
		ids: { openlibrary: 'OL900011W', goodreads: '900011' }, mergedFrom: ['bk-salt-lantern-old'],
		editions: [
			{ id: 'ed-salt-lantern-ebook', format: 'ebook', published: '2015-03-10', publisher: 'Harrow & Finch', isbns: [isbn(110001)], asins: ['B0FAKE0001'], pages: 412 },
			{ id: 'ed-salt-lantern-audio', format: 'audiobook', published: '2015-09-01', publisher: 'Finch Audio', asins: ['B0FAKE0002', 'B0FAKE0022'], narrators: ['Imogen Vale'], length_ms: 13 * hour + 1_260_000, abridged: false, production: 'one_reader' },
			{ id: 'ed-salt-lantern-audio-cast', format: 'audiobook', published: '2021-11', publisher: 'Finch Audio', asins: ['B0FAKE0003'], narrators: ['Oren Pike', 'Lucia Marsh'], length_ms: 14 * hour, production: 'full_cast', title: 'The Salt Lantern (Full Cast)' },
			{ id: 'ed-salt-lantern-ebook-de', format: 'ebook', language: 'de', title: 'Die Salzlaterne', published: '2017', publisher: 'Verlag Nordlicht', isbns: [isbn(110002)], pages: 448 },
			{ id: 'ed-salt-lantern-print', format: 'print', published: '2015-03-10', publisher: 'Harrow & Finch', isbns: [isbn(110003)], pages: 420 }
		]
	},
	// Only an ebook, between two books of its series.
	{
		id: 'bk-ferrymans-ledger', title: "The Ferryman's Ledger", published: '2016-05-17', authors: ['au-mara-ellwood'], series: [['se-tidewater-lamps', '1.5', 1.5, true]],
		genres: ['Fantasy', 'Novella'], color: '#5f3b1f', rating: [3.9, 240], ids: { goodreads: '900012' },
		overview: 'Every crossing is written down. One night a name is written twice.',
		editions: [{ id: 'ed-ferrymans-ledger-ebook', format: 'ebook', published: '2016-05-17', publisher: 'Harrow & Finch', isbns: [isbn(120001)], pages: 96 }]
	},
	{
		id: 'bk-drowned-observatory', title: 'The Drowned Observatory', published: '2018-10-02', authors: ['au-mara-ellwood'],
		series: [['se-tidewater-lamps', '2', 2, true]], genres: ['Fantasy'], color: '#2b2f6b', rating: [4.4, 1204], ids: { openlibrary: 'OL900013W', goodreads: '900013' },
		overview: 'The observatory opens at low water. Wren has six hours to read a sky that is not above her.',
		editions: [
			{ id: 'ed-drowned-observatory-ebook', format: 'ebook', published: '2018-10-02', publisher: 'Harrow & Finch', isbns: [isbn(130001)], pages: 508 },
			{ id: 'ed-drowned-observatory-audio', format: 'audiobook', published: '2018-10-02', publisher: 'Finch Audio', asins: ['B0FAKE0013'], narrators: ['Imogen Vale'], length_ms: 16 * hour + 2_700_000 }
		]
	},
	// Not out yet, and the audiobook comes a month after the ebook.
	{
		id: 'bk-glass-harbour', title: 'The Glass Harbour', published: bookDay(20), authors: ['au-mara-ellwood'], series: [['se-tidewater-lamps', '3', 3, true]],
		genres: ['Fantasy'], color: '#3f7f78', ids: {}, overview: 'The last lamp is on the far side of a harbour nobody has sailed into and out of again.',
		editions: [
			{ id: 'ed-glass-harbour-ebook', format: 'ebook', published: bookDay(20), publisher: 'Harrow & Finch', isbns: [isbn(140001)] },
			{ id: 'ed-glass-harbour-audio', format: 'audiobook', published: bookDay(50), publisher: 'Finch Audio', asins: ['B0FAKE0014'], narrators: ['Imogen Vale'] }
		]
	},
	// Two authors.
	{
		id: 'bk-quiet-sea', title: 'Cartographers of the Quiet Sea', published: '2020-06-23', authors: ['au-tobias-renn', 'au-mara-ellwood'], genres: ['Historical Fiction'],
		color: '#6b2b3f', rating: [4, 512], ids: { goodreads: '900015' }, overview: 'Two rival map makers are paid by the same king to chart the same empty water.',
		editions: [
			{ id: 'ed-quiet-sea-ebook', format: 'ebook', published: '2020-06-23', publisher: 'Longshore', isbns: [isbn(150001)], pages: 377 },
			{ id: 'ed-quiet-sea-audio', format: 'audiobook', published: '2020-07-14', publisher: 'Longshore Audio', asins: ['B0FAKE0015'], narrators: ['Oren Pike'], length_ms: 11 * hour }
		]
	},
	// Only an audiobook.
	{
		id: 'bk-night-trains', title: 'Night Trains, Short Nights', published: '2022-01-18', authors: ['au-tobias-renn'], genres: ['Short Stories'], color: '#1c1c3a', rating: [4.1, 88],
		ids: {}, overview: 'Nine stories recorded for the hours between one station and the next.',
		editions: [{ id: 'ed-night-trains-audio', format: 'audiobook', published: '2022-01-18', publisher: 'Longshore Audio', asins: ['B0FAKE0016'], narrators: ['Tobias Renn'], length_ms: 5 * hour + 900_000 }]
	},
	{
		id: 'bk-orchard-wall', title: 'The Orchard Wall', published: '1961', authors: ['au-ines-calloway'], series: [['se-northern-shores', '1', 1, true]], genres: ['Classics'], color: '#6f7f3f', ids: { openlibrary: 'OL900017W' }, overview: '',
		editions: [{ id: 'ed-orchard-wall-ebook', format: 'ebook', published: '2009', publisher: 'Longshore', isbns: [isbn(170001)], pages: 230 }]
	},
	{
		id: 'bk-velvet-tide', title: 'The Velvet Tide', published: '2019-02-14', authors: ['au-tobias-renn'], genres: ['Romance'], adult: true, color: '#8f2b4f', ids: {}, overview: 'A summer, a boathouse and two people who should have known better.',
		editions: [{ id: 'ed-velvet-tide-ebook', format: 'ebook', published: '2019-02-14', publisher: 'Longshore', isbns: [isbn(180001)], pages: 301 }]
	},
	// The server is still fetching this one: one whole lookup of the app (an ask and two more) gets a 202.
	{
		id: 'bk-slow-orchard', title: 'The Slow Orchard', published: '1974-09', authors: ['au-ines-calloway'], genres: ['Classics'], color: '#4f6b2b', ids: {}, overview: 'Forty years of one family and one row of pear trees.', slow: 3,
		editions: [{ id: 'ed-slow-orchard-ebook', format: 'ebook', published: '2011-09', publisher: 'Longshore', isbns: [isbn(190001)], pages: 344 }]
	},
	// A title longer than a file name may be, by nine authors.
	{
		id: 'bk-long-watch', title: `The Long Watch: Being a Full and Faithful Account of ${'the Lamps, the Tides, the Ferries and '.repeat(6)}the People of Harrow Point`, published: '2012-04-03',
		authors: ['au-mara-ellwood', ...Array.from({ length: 8 }, (_, i) => `au-crew-${i + 1}`)], genres: ['Anthologies'], color: '#3a4f5f', ids: {}, overview: 'Everyone who ever kept the lamp writes one chapter.',
		editions: [
			{ id: 'ed-long-watch-ebook', format: 'ebook', published: '2012-04-03', publisher: 'Harrow & Finch', isbns: [isbn(200001)], pages: 1204 },
			{ id: 'ed-long-watch-audio', format: 'audiobook', published: '2013-05-07', publisher: 'Finch Audio', asins: ['B0FAKE0020'], narrators: ['Imogen Vale', 'Oren Pike', 'Lucia Marsh'], length_ms: 41 * hour, production: 'full_cast' }
		]
	},
	// Signs a folder name cannot hold, and an author of one word.
	{
		id: 'bk-either-or', title: 'Either/Or: Who Lit the Lamp?', published: '2010-10-10', authors: ['au-quillon'], genres: ['Mystery'], color: '#5f2b2b', ids: {}, overview: 'Two keepers, one match.',
		editions: [{ id: 'ed-either-or-ebook', format: 'ebook', published: '2010-10-10', publisher: 'Longshore', isbns: [isbn(210001)], pages: 280 }]
	},
	// One book, not a collection.
	{
		id: 'bk-small-storms', title: 'A Small Collection of Storms', published: '2013-06-04', authors: ['au-quillon'], genres: ['Fiction'], color: '#3b4b6b', ids: {}, overview: 'She keeps them in jars.',
		editions: [{ id: 'ed-small-storms-audio', format: 'audiobook', published: '2013-06-04', publisher: 'Longshore Audio', asins: ['B0FAKE0024'], narrators: ['Sefa Holt'], length_ms: 7.5 * hour, abridged: false }]
	},
	{
		id: 'bk-copper-meridian', title: 'The Copper Meridian', published: '2021-04-12', authors: ['au-corin-falk'], series: [['se-iron-atlas', '1', 1, true]],
		genres: ['Historical Fiction'], color: '#6b4a2b', rating: [4.3, 410], ids: { openlibrary: 'OL900091W' },
		overview: 'An apprentice instrument maker charts a lost meridian across winter waters.',
		editions: [
			{ id: 'ed-copper-meridian-ebook', format: 'ebook', published: '2021-04-12', publisher: 'Longshore', isbns: [isbn(910001)], pages: 360 },
			{ id: 'ed-copper-meridian-audio', format: 'audiobook', published: '2021-04-19', publisher: 'Longshore Audio', asins: ['B0FAKE0091'], narrators: ['Oren Pike'], length_ms: 10 * hour }
		]
	},
	{
		id: 'bk-brass-compass', title: 'The Brass Compass', published: bookDay(20), authors: ['au-corin-falk'], series: [['se-iron-atlas', '2', 2, true]],
		genres: ['Historical Fiction'], color: '#3f5f6b', ids: { openlibrary: 'OL900092W' },
		overview: 'A second voyage sets out before the charts from the first have dried.',
		editions: [
			{ id: 'ed-brass-compass-ebook', format: 'ebook', published: bookDay(20), publisher: 'Longshore', isbns: [isbn(920001)], pages: 388 },
			{ id: 'ed-brass-compass-audio', format: 'audiobook', published: bookDay(50), publisher: 'Longshore Audio', asins: ['B0FAKE0092'], narrators: ['Oren Pike'], length_ms: 11 * hour }
		]
	},
	// Written in other scripts, one of them from right to left.
	{
		id: 'bk-night-market', title: '夜市の灯台守', titles: { en: 'The Lighthouse Keeper of the Night Market' }, language: 'ja', published: '2019-07-07', authors: ['au-akari'], genres: ['Fantasy'], color: '#6b2f5a', ids: {}, overview: '市場が閉まると、灯りがともる。',
		editions: [{ id: 'ed-night-market-ebook', format: 'ebook', language: 'ja', published: '2019-07-07', publisher: '潮騒書房', isbns: [isbn(230001)], pages: 256 }]
	},
	{
		id: 'bk-moon-well', title: 'بئر القمر: أين ذهب الماء؟', language: 'ar', published: '2017-01-15', authors: ['au-salma'], genres: ['Fantasy'], color: '#2f6b4a', ids: {}, overview: 'في كل ليلة ينزل القمر إلى البئر.',
		editions: [{ id: 'ed-moon-well-ebook', format: 'ebook', language: 'ar', published: '2017-01-15', publisher: 'دار المنارة', isbns: [isbn(240001)], pages: 198 }]
	},
	// Listed, but the server has no details of it.
	{ id: 'bk-lost-letters', title: 'The Lost Letters', published: '1979', authors: ['au-ines-calloway'], genres: [], color: '#777777', ids: {}, overview: '', missing: true, editions: [] }
];

/** @param {string} v @param {number} w @param {number} h @param {string} color */
const picture = (v, w, h, color) => ({ v, w, h, color });
/** @param {{ color: string }} x @param {boolean} [square] */
const cover = (x, square) => picture('c1', 1000, square ? 1000 : 1500, x.color);

/** @param {FakeBook} b */
const authorsOf = (b) => b.authors.map((id) => ({ id, name: fakeAuthors.find((a) => a.id === id)?.name }));
/** @param {FakeBook} b */
const seriesOf = (b) => (b.series ?? []).map(([id, position, sort, main]) => ({ id, name: fakeBookSeries.find((s) => s.id === id)?.name, position, position_sort: sort, ...(main ? { main } : {}) }));
/** @param {FakeBook} b @param {string} format */
const has = (b, format) => b.editions.some((e) => e.format === format);

/** @param {FakeBook} b @param {string} [matched] */
function row(b, matched) {
	return {
		id: b.id, title: b.title, ...(b.subtitle ? { subtitle: b.subtitle } : {}), authors: authorsOf(b), series: seriesOf(b), language: b.language ?? 'en', first_published: b.published,
		cover: cover(b), ...(b.adult ? { adult: true } : {}), has_ebook: has(b, 'ebook'), has_audiobook: has(b, 'audiobook'), ...(matched ? { matched_edition: matched } : {})
	};
}

/** @param {FakeBook} b @param {string} lang */
function details(b, lang) {
	/** @param {string} format */
	const preferred = (format) => (b.editions.find((e) => e.format === format && (e.language ?? 'en') === lang) ?? b.editions.find((e) => e.format === format))?.id;
	return {
		schema_version: 1, id: b.id, ...(b.mergedFrom ? { merged_from: b.mergedFrom } : {}), title: b.titles?.[lang] ?? b.title, ...(b.subtitle ? { subtitle: b.subtitle } : {}),
		other_names: [b.title, ...Object.values(b.titles ?? {})], overview: b.overview, language: b.language ?? 'en', first_published: b.published, authors: authorsOf(b), series: seriesOf(b), genres: b.genres,
		adult: b.adult ?? false, ids: b.ids, cover: cover(b), ...(b.rating ? { rating: { value: b.rating[0], max: 5, votes: b.rating[1] } } : {}),
		preferred_ebook: preferred('ebook'), preferred_audiobook: preferred('audiobook'),
		editions: b.editions.map((e) => ({ ...e, title: e.title ?? b.title, language: e.language ?? 'en', cover: cover(b, e.format === 'audiobook') })), editions_complete: true
	};
}

/** @template T @param {T[]} all @param {URLSearchParams} q @param {(x: T) => unknown} show */
function pageOf(all, q, show) {
	const page = Number(q.get('page') ?? 1);
	const limit = Number(q.get('limit') ?? 20);
	return { page, total_pages: Math.ceil(all.length / limit), total_results: all.length, books: all.slice((page - 1) * limit, page * limit).map(show) };
}

/** One flat colour as a lossless WebP: every code has one symbol, so the pixels take no bits. @param {number} w @param {number} h @param {string} color */
function webp(w, h, color) {
	/** @type {number[]} */
	const bits = [];
	/** @param {number} value @param {number} n */
	const put = (value, n) => {
		for (let i = 0; i < n; i++) bits.push((value >> i) & 1);
	};
	const rgb = Number.parseInt(color.slice(1), 16);
	put(0x2f, 8);
	put(w - 1, 14);
	put(h - 1, 14);
	put(0, 1 + 3); // no alpha, version 0
	put(0, 1 + 1 + 1); // no transform, no colour cache, one group of codes
	// Green, red, blue, alpha and distance: a simple code of one 8-bit symbol each.
	for (const symbol of [(rgb >> 8) & 255, rgb >> 16, rgb & 255, 255, 0]) {
		put(0b101, 3);
		put(symbol, 8);
	}
	const data = Buffer.alloc(Math.ceil(bits.length / 8));
	bits.forEach((bit, i) => (data[i >> 3] |= bit << (i & 7)));
	const padded = data.length % 2 ? Buffer.concat([data, Buffer.alloc(1)]) : data;
	const head = Buffer.alloc(20);
	head.write('RIFF', 0);
	head.writeUInt32LE(12 + padded.length, 4);
	head.write('WEBPVP8L', 8);
	head.writeUInt32LE(data.length, 16);
	return Buffer.concat([head, padded]);
}

/** @param {import('node:http').ServerResponse} res @param {string} kind @param {string} id @param {number} width */
function servePicture(res, kind, id, width) {
	const book = fakeBooks.find((b) => (kind === 'book' ? b.id === id : b.editions.some((e) => e.id === id)));
	const found = kind === 'author' ? fakeAuthors.find((a) => a.id === id) : book;
	if (!found) return send(res, 404, {});
	const square = kind === 'author' || book?.editions.some((e) => e.id === id && e.format === 'audiobook');
	res.writeHead(200, { 'Content-Type': 'image/webp', 'Cache-Control': 'public, max-age=31536000, immutable' });
	res.end(webp(width, square ? width : width * 1.5, found.color));
}

/** The book questions since the last clear, as path and query. @type {string[]} */
let asked = [];

/**
 * bookControls answers the tests' own calls under /lab/ on the fake metadata server:
 * /lab/books/date?id=ID&published=DATE moves the date of an edition or of a book (left out: no date is known);
 * /lab/books/asked lists the book questions, and with ?clear=1 forgets them after.
 * @param {import('node:http').ServerResponse} res @param {URL} url
 */
export function bookControls(res, url) {
	if (url.pathname === '/lab/books/asked') {
		const all = asked;
		if (url.searchParams.has('clear')) asked = [];
		return send(res, 200, all);
	}
	const id = url.searchParams.get('id');
	const found = url.pathname === '/lab/books/date' && (fakeBooks.find((b) => b.id === id) ?? fakeBooks.flatMap((b) => b.editions).find((e) => e.id === id));
	if (!found) return send(res, 404, { error: 'no such book or edition' });
	found.published = url.searchParams.get('published') || undefined;
	send(res, 200, { id, published: found.published });
}

/** How often each slow book was asked for. @type {Map<string, number>} */
const slowAsks = new Map();

/** @param {import('node:http').ServerResponse} res @param {FakeBook | undefined} b @param {string} lang */
function serveBook(res, b, lang) {
	if (!b || b.missing) return send(res, 404, { error: { code: 'not_found', retry_after_seconds: 0 } });
	const asks = (slowAsks.get(b.id) ?? 0) + 1;
	slowAsks.set(b.id, asks);
	if (asks <= (b.slow ?? 0)) {
		res.setHeader('Retry-After', '1');
		return send(res, 202, { state: 'fetching', position: 0, message: 'Still fetching this book' });
	}
	send(res, 200, details(b, lang));
}

/**
 * Answers everything about books on the fake metadata server.
 * @param {import('node:http').IncomingMessage} req @param {import('node:http').ServerResponse} res @param {URL} url
 */
export function fakeBooksServe(req, res, url) {
	const q = url.searchParams;
	const img = url.pathname.match(/^\/v1\/img\/([a-z-]+)\/([A-Za-z0-9-]+)\/(250|500|1000)\.webp$/);
	if (img) return servePicture(res, img[1], img[2], Number(img[3]));
	if (req.headers.authorization !== `Bearer ${fakeInstallToken}`) return send(res, 401, { error: { code: 'unauthorized', retry_after_seconds: 0 } });
	asked.push(url.pathname + url.search);
	const lang = (q.get('lang') ?? 'en').split('-')[0];
	const path = url.pathname.slice('/v1/books/'.length).split('/').map(decodeURIComponent);
	const words = squash(q.get('q') ?? '');
	/** @param {FakeBook} b @param {string} site @param {string} value */
	const edition = (b, site, value) => b.editions.find((e) => (site === 'isbn' ? e.isbns : site === 'asin' ? e.asins : undefined)?.includes(value))?.id;
	/** @param {FakeBook} b */
	const names = (b) => authorsOf(b).map((a) => a.name).join(' ');

	if (path[0] === 'search') {
		const site = q.has('isbn') ? 'isbn' : q.has('asin') ? 'asin' : '';
		const value = q.get(site) ?? '';
		const author = squash(q.get('author') ?? '');
		const found = fakeBooks.filter((b) => (site ? edition(b, site, value) : words && squash([b.title, ...Object.values(b.titles ?? {}), names(b), ...seriesOf(b).map((s) => s.name)].join(' ')).includes(words) && squash(names(b)).includes(author)));
		return send(res, 200, { schema_version: 1, ...pageOf(found, q, (b) => row(b, site && edition(b, site, value))) });
	}
	if (path[0] === 'by') return serveBook(res, fakeBooks.find((b) => b.ids[path[1]] === path[2] || edition(b, path[1], path[2])), lang);
	if (path[0] === 'authors' && path[1] === 'search') {
		const found = fakeAuthors.filter((a) => words && squash([a.name, ...a.other_names].join(' ')).includes(words));
		return send(res, 200, { schema_version: 1, authors: found.map((a) => ({ id: a.id, name: a.name, photo: cover(a, true), book_count: fakeBooks.filter((b) => b.authors.includes(a.id)).length })) });
	}
	if (path[0] === 'authors') {
		const a = fakeAuthors.find((x) => x.id === path[1]);
		if (!a) return send(res, 404, { error: { code: 'not_found', retry_after_seconds: 0 } });
		const { color, ...known } = a;
		const books = fakeBooks.filter((b) => b.authors.includes(a.id));
		const inSeries = fakeBookSeries.map((s) => ({ id: s.id, name: s.name, book_count: books.filter((b) => b.series?.some((x) => x[0] === s.id)).length })).filter((s) => s.book_count);
		return send(res, 200, { schema_version: 1, ...known, photo: cover({ color }, true), series: inSeries, ...pageOf(books, q, (b) => row(b)), books_complete: true });
	}
	if (path[0] === 'series') {
		const s = fakeBookSeries.find((x) => x.id === path[1]);
		if (!s) return send(res, 404, { error: { code: 'not_found', retry_after_seconds: 0 } });
		/** @param {FakeBook} b */
		const place = (b) => b.series?.find((x) => x[0] === s.id)?.[2] ?? 0;
		const books = fakeBooks.filter((b) => b.series?.some((x) => x[0] === s.id)).sort((a, b) => place(a) - place(b));
		const authors = fakeAuthors.filter((a) => books.some((b) => b.authors.includes(a.id))).map((a) => ({ id: a.id, name: a.name }));
		return send(res, 200, { schema_version: 1, ...s, authors, books: books.map((b) => row(b)), books_complete: true });
	}
	serveBook(res, fakeBooks.find((b) => b.id === path[0] || b.mergedFrom?.includes(path[0])), lang);
}
