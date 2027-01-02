// A fake Open Library server on 127.0.0.1 for Your own keys book tests.
// Every book, author and ISBN is invented (matching fakes/books.mjs where they overlap).
import { createServer } from 'node:http';
import { openLibraryPort } from './ports.mjs';
import { send } from './http.mjs';

/** Minimal valid 1x1 JPEG for cover/author photo endpoints. */
const tinyJpeg = Buffer.from(
	'/9j/4AAQSkZJRgABAQEASABIAAD/2wBDAP//////////////////////////////////////////////////////////////////////////////////////wgALCAABAAEBAREA/8QAFBABAAAAAAAAAAAAAAAAAAAAAP/aAAgBAQABPxA=',
	'base64'
);

/** Compute ISBN-13 check digit matching fakes/books.mjs. @param {number} n */
function isbn(n) {
	const d = `978000${String(n).padStart(6, '0')}`;
	const sum = [...d].reduce((s, c, i) => s + Number(c) * (i % 2 ? 3 : 1), 0);
	return d + String((10 - (sum % 10)) % 10);
}

const olAuthors = {
	OL900001A: {
		key: '/authors/OL900001A',
		name: 'Mara Ellwood',
		bio: 'Mara Ellwood writes stories of islands, lighthouses and quiet tides.',
		alternate_names: ['M. J. Ellwood'],
		birth_date: '1971-04-12',
		photos: [77101]
	}
};

const olWorks = {
	OL900011W: {
		key: '/works/OL900011W',
		title: 'The Salt Lantern',
		subtitle: 'A Novel',
		description: { type: '/type/text', value: 'When the lamp on Harrow Point goes out, Wren Adair rows out to light it.' },
		first_publish_date: '2015-03-10',
		subjects: ['Fantasy', 'Adventure'],
		covers: [77011],
		authors: [{ author: { key: '/authors/OL900001A' } }],
		editions: [
			{
				key: '/books/OL50011M',
				title: 'The Salt Lantern',
				publishers: ['Harrow & Finch'],
				publish_date: '2015-03-10',
				physical_format: 'Hardcover',
				isbn_13: [isbn(110003)],
				number_of_pages: 420,
				languages: [{ key: '/languages/eng' }],
				identifiers: { goodreads: ['900011'] },
				works: [{ key: '/works/OL900011W' }]
			},
			{
				key: '/books/OL50012M',
				title: 'The Salt Lantern',
				publishers: ['Harrow & Finch'],
				publish_date: '2015-03-10',
				physical_format: 'ebook',
				isbn_13: [isbn(110001)],
				number_of_pages: 412,
				languages: [{ key: '/languages/eng' }],
				identifiers: { amazon: ['B0FAKE0001'] },
				works: [{ key: '/works/OL900011W' }]
			}
		]
	},
	OL900013W: {
		key: '/works/OL900013W',
		title: 'The Drowned Observatory',
		description: 'The observatory opens at low water.',
		first_publish_date: '2018-10-02',
		subjects: ['Fantasy'],
		covers: [77013],
		authors: [{ author: { key: '/authors/OL900001A' } }],
		editions: [
			{
				key: '/books/OL50013M',
				title: 'The Drowned Observatory',
				publishers: ['Harrow & Finch'],
				publish_date: '2018-10-02',
				physical_format: 'ebook',
				isbn_13: [isbn(130001)],
				number_of_pages: 508,
				languages: [{ key: '/languages/eng' }],
				works: [{ key: '/works/OL900013W' }]
			}
		]
	},
	// Open Library-only book (not in HolyArrs fakeBooks, ebook edition only — no audiobook edition).
	OL900077W: {
		key: '/works/OL900077W',
		title: 'The Fog Signal',
		subtitle: 'Notes from Outer Shoal',
		description: 'A winter foghorn station keeps watch over an abandoned sound.',
		first_publish_date: '2023-11-04',
		subjects: ['Maritime', 'Fiction'],
		covers: [77001],
		authors: [{ author: { key: '/authors/OL900001A' } }],
		editions: [
			{
				key: '/books/OL50077M',
				title: 'The Fog Signal',
				publishers: ['Shoal Press'],
				publish_date: '2023-11-04',
				physical_format: 'ebook',
				isbn_13: [isbn(177001)],
				number_of_pages: 294,
				languages: [{ key: '/languages/eng' }],
				works: [{ key: '/works/OL900077W' }]
			}
		]
	}
};

const allEditions = Object.values(olWorks).flatMap((w) => w.editions);

/** Starts the fake Open Library HTTP server on 127.0.0.1. */
export function startOpenLibraryFake() {
	/** @type {string[]} */
	let asked = [];
	const srv = createServer((req, res) => {
		const url = new URL(req.url ?? '/', `http://127.0.0.1:${openLibraryPort}`);
		if (url.pathname === '/lab/asked') {
			const out = asked;
			if (url.searchParams.has('clear')) asked = [];
			return send(res, 200, out);
		}
		asked.push(url.pathname + url.search);

		// Covers and author photos.
		if (/^\/[ba]\/id\/\d+-[SML]\.jpg$/.test(url.pathname)) {
			res.writeHead(200, { 'Content-Type': 'image/jpeg', 'Cache-Control': 'public, max-age=86400' });
			res.end(tinyJpeg);
			return;
		}

		if (url.pathname === '/search.json') {
			const q = (url.searchParams.get('q') ?? '').toLowerCase();
			const isbnQ = (url.searchParams.get('isbn') ?? '').replace(/[-\s]/g, '');
			const docs = Object.values(olWorks)
				.filter((w) => {
					if (isbnQ) return w.editions.some((e) => (e.isbn_13 ?? []).includes(isbnQ));
					const hay = `${w.title} ${w.subtitle ?? ''} Mara Ellwood`.toLowerCase();
					return q && hay.includes(q);
				})
				.map((w) => ({
					key: w.key,
					title: w.title,
					subtitle: w.subtitle,
					author_key: ['OL900001A'],
					author_name: ['Mara Ellwood'],
					first_publish_year: Number(w.first_publish_date.slice(0, 4)),
					cover_i: w.covers[0],
					language: ['eng'],
					edition_count: w.editions.length
				}));
			return send(res, 200, { numFound: docs.length, docs });
		}

		if (url.pathname === '/search/authors.json') {
			const q = (url.searchParams.get('q') ?? '').toLowerCase();
			const docs = Object.values(olAuthors)
				.filter((a) => a.name.toLowerCase().includes(q))
				.map((a) => ({ key: a.key.replace('/authors/', ''), name: a.name, work_count: Object.keys(olWorks).length }));
			return send(res, 200, { docs });
		}

		const isbnMatch = url.pathname.match(/^\/isbn\/([0-9X]+)\.json$/);
		if (isbnMatch) {
			const ed = allEditions.find((e) => (e.isbn_13 ?? []).includes(isbnMatch[1]));
			if (!ed) return send(res, 404, { error: 'not found' });
			res.writeHead(302, { Location: `${ed.key}.json` });
			res.end();
			return;
		}

		const bookMatch = url.pathname.match(/^\/books\/(OL\d+M)\.json$/);
		if (bookMatch) {
			const ed = allEditions.find((e) => e.key === `/books/${bookMatch[1]}`);
			return ed ? send(res, 200, ed) : send(res, 404, { error: 'not found' });
		}

		const edMatch = url.pathname.match(/^\/works\/(OL\d+W)\/editions\.json$/);
		if (edMatch) {
			const w = olWorks[/** @type {keyof typeof olWorks} */ (edMatch[1])];
			return w ? send(res, 200, { entries: w.editions }) : send(res, 404, { error: 'not found' });
		}

		const workMatch = url.pathname.match(/^\/works\/(OL\d+W)\.json$/);
		if (workMatch) {
			const w = olWorks[/** @type {keyof typeof olWorks} */ (workMatch[1])];
			if (!w) return send(res, 404, { error: 'not found' });
			const { editions: _e, ...rest } = w;
			return send(res, 200, rest);
		}

		const auWorksMatch = url.pathname.match(/^\/authors\/(OL\d+A)\/works\.json$/);
		if (auWorksMatch) {
			const a = olAuthors[/** @type {keyof typeof olAuthors} */ (auWorksMatch[1])];
			if (!a) return send(res, 404, { error: 'not found' });
			const entries = Object.values(olWorks).map((w) => ({
				key: w.key,
				title: w.title,
				subtitle: w.subtitle,
				first_publish_date: w.first_publish_date,
				covers: w.covers
			}));
			return send(res, 200, { size: entries.length, entries });
		}

		const auMatch = url.pathname.match(/^\/authors\/(OL\d+A)\.json$/);
		if (auMatch) {
			const a = olAuthors[/** @type {keyof typeof olAuthors} */ (auMatch[1])];
			return a ? send(res, 200, a) : send(res, 404, { error: 'not found' });
		}

		send(res, 404, { error: 'not found' });
	});
	srv.listen(openLibraryPort, '127.0.0.1');
	return srv;
}
