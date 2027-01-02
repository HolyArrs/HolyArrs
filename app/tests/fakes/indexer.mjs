import { createServer } from 'node:http';
import { indexerKey, indexerPort } from './ports.mjs';
import { send, squash } from './http.mjs';
import { bookItem, bookReleases, bookTorrent, findBooks, setBookFiles } from './book-releases.mjs';
import { fakeArtists } from './artists.mjs';
import { tmdbMovies } from './movies.mjs';
import { fakeShows } from './shows.mjs';

const allowKeylessIndexer = process.env.HOLYARRS_E2E_INDEXER_NO_KEY === '1';

/** How long the fake Source takes to answer a movie search. */
export const searchDelayMs = 2500;

/** @param {number} tmdbId @param {number} releaseNumber */
export const movieReleaseHash = (tmdbId, releaseNumber) => `${tmdbId}`.padStart(8, '0') + `${releaseNumber}`.repeat(32);

/** @param {typeof tmdbMovies[number]} m */
function releasesFor(m) {
	const dotted = `${m.title.replace(/[^A-Za-z0-9]+/g, '.')}.${m.release_date.slice(0, 4)}`;
	// The Lantern Keepers' 1080p copy says it holds 3 files and its .torrent can be read (packTorrent); no test picks it.
	const pack = (/** @type {string} */ hash) => m.id === 900001 && hash === movieReleaseHash(m.id, 1);
	const one = (/** @type {string} */ name, /** @type {number} */ size, /** @type {number} */ seeders, /** @type {string} */ hash) =>
		`<item><title>${name}</title><guid>${name}</guid><pubDate>Mon, 01 Jan 2024 00:00:00 +0000</pubDate>` +
		`<enclosure url="http://127.0.0.1:${indexerPort}/${pack(hash) ? 'pack' : 'dl'}/${hash}.torrent" length="${size}" type="application/x-bittorrent"/>` +
		`<torznab:attr name="seeders" value="${seeders}"/><torznab:attr name="peers" value="${seeders + 5}"/><torznab:attr name="infohash" value="${hash}"/>` +
		(pack(hash) ? '<torznab:attr name="files" value="3"/>' : '') + '</item>';
	return one(`${dotted}.1080p.WEB-DL.H264-HOLYARRS`, 4_000_000_000, 50, movieReleaseHash(m.id, 1)) +
		one(`${dotted}.720p.WEB.H264-HOLYARRS`, 1_500_000_000, 20, movieReleaseHash(m.id, 2)) +
		one(`${dotted}.HDCAM.x264-NOPE`, 1_000_000_000, 5, movieReleaseHash(m.id, 3));
}

/**
 * albumReleasesFor answers an album search (t=music, or a text search that
 * names an artist and one of its albums): a FLAC copy, an MP3 320 copy and
 * a 128 kbps copy the music Pick rules refuse. Sizes suit a 10-minute album.
 * @param {string} artist
 * @param {string} album
 * @param {string} year
 */
export function albumReleasesFor(artist, album, year) {
	const one = (/** @type {string} */ name, /** @type {number} */ size, /** @type {number} */ seeders) => {
		const hash = [...name].reduce((h, c) => (h * 31 + c.charCodeAt(0)) >>> 0, 11).toString(16).padStart(8, '0').repeat(5);
		return `<item><title>${name}</title><guid>${name}</guid><pubDate>Mon, 01 Jan 2024 00:00:00 +0000</pubDate>` +
			`<enclosure url="http://127.0.0.1:${indexerPort}/dl/${hash}.torrent" length="${size}" type="application/x-bittorrent"/>` +
			`<torznab:attr name="seeders" value="${seeders}"/><torznab:attr name="peers" value="${seeders + 5}"/><torznab:attr name="infohash" value="${hash}"/></item>`;
	};
	const base = `${artist} - ${album} (${year})`;
	return one(`${base} [FLAC]`, 60_000_000, 30) + one(`${base} [MP3 320]`, 20_000_000, 40) + one(`${base} [128kbps]`, 9_000_000, 50);
}

/**
 * showReleasesFor answers a show search (t=tvsearch): for an episode a
 * 1080p and a 720p web copy; for a whole season a 1080p season pack beside
 * the 1080p copy of each aired episode of that season.
 * @param {typeof fakeShows[number]} s
 * @param {number} season
 * @param {number | null} ep
 */
function showReleasesFor(s, season, ep) {
	const dotted = s.name.replace(/[^A-Za-z0-9]+/g, '.');
	const two = (/** @type {number} */ n) => String(n).padStart(2, '0');
	const aired = s.episodes.filter((e) => Number(e[0]) === season && String(e[3]) < '2090');
	// Posted the day after what it holds aired (the last aired episode for a season pack): HolyArrs refuses a
	// Release posted before its episode came out as a likely fake.
	const holds = ep !== null ? aired.filter((e) => Number(e[1]) === ep) : aired;
	const last = holds.map((e) => String(e[3])).sort().pop();
	const posted = (last ? new Date(Date.parse(`${last}T00:00:00Z`) + 86_400_000) : new Date(Date.UTC(2024, 0, 1))).toUTCString().replace('GMT', '+0000');
	const one = (/** @type {string} */ name, /** @type {number} */ size, /** @type {number} */ seeders) => {
		const hash = [...name].reduce((h, c) => (h * 31 + c.charCodeAt(0)) >>> 0, 7).toString(16).padStart(8, '0').repeat(5);
		return `<item><title>${name}</title><guid>${name}</guid><pubDate>${posted}</pubDate>` +
			`<enclosure url="http://127.0.0.1:${indexerPort}/dl/${hash}.torrent" length="${size}" type="application/x-bittorrent"/>` +
			`<torznab:attr name="seeders" value="${seeders}"/><torznab:attr name="peers" value="${seeders + 5}"/><torznab:attr name="infohash" value="${hash}"/></item>`;
	};
	if (ep !== null) {
		const code = `S${two(season)}E${two(ep)}`;
		return one(`${dotted}.${code}.1080p.WEB-DL.H264-HOLYARRS`, 1_200_000_000, 40) + one(`${dotted}.${code}.720p.WEB.H264-HOLYARRS`, 600_000_000, 30) +
			('uhd' in s ? one(`${dotted}.${code}.2160p.WEB-DL.DV.H265-HOLYARRS`, 6_000_000_000, 35) : '');
	}
	return one(`${dotted}.S${two(season)}.1080p.WEB-DL.H264-HOLYARRS`, aired.length * 1_200_000_000, 60) +
		('uhd' in s ? one(`${dotted}.S${two(season)}.2160p.WEB-DL.DV.H265-HOLYARRS`, aired.length * 6_000_000_000, 45) : '') +
		aired.map((e) => one(`${dotted}.S${two(season)}E${two(Number(e[1]))}.1080p.WEB-DL.H264-HOLYARRS`, 1_200_000_000, 40)).join('');
}

/** The fake indexer's info hash for an anime Release name. @param {string} name */
export const animeReleaseHash = (name) => [...name].reduce((h, c) => (h * 31 + c.charCodeAt(0)) >>> 0, 13).toString(16).padStart(8, '0').repeat(5);

/**
 * animeReleasesFor answers an anime show's episode search the way fansub
 * groups name things: by running number, never by season. season 0 means
 * ep is already a running number (a show set to absolute order); otherwise
 * the running number is counted over the regular episodes in aired order.
 * It gives a 1080p and a 720p copy of the episode asked for and a 1080p
 * copy of the next one, as a text search on a real site also brings back.
 * @param {typeof fakeShows[number]} s
 * @param {number} season
 * @param {number | null} ep
 */
function animeReleasesFor(s, season, ep) {
	if (ep === null) return '';
	const regular = s.episodes.filter((e) => Number(e[0]) > 0);
	const abs = season === 0 ? ep : regular.findIndex((e) => Number(e[0]) === season && Number(e[1]) === ep) + 1;
	if (abs < 1) return '';
	const one = (/** @type {string} */ name, /** @type {number} */ size, /** @type {number} */ seeders) => {
		const hash = animeReleaseHash(name);
		return `<item><title>${name}</title><guid>${name}</guid><pubDate>Mon, 01 Jan 2024 00:00:00 +0000</pubDate>` +
			`<enclosure url="http://127.0.0.1:${indexerPort}/dl/${hash}.torrent" length="${size}" type="application/x-bittorrent"/>` +
			`<torznab:attr name="seeders" value="${seeders}"/><torznab:attr name="peers" value="${seeders + 5}"/><torznab:attr name="infohash" value="${hash}"/></item>`;
	};
	const two = (/** @type {number} */ n) => String(n).padStart(2, '0');
	return one(`[Lab Fansub] ${s.name} - ${two(abs)} [1080p]`, 1_300_000_000, 60) + one(`[Lab Fansub] ${s.name} - ${two(abs)} [720p]`, 650_000_000, 45) +
		(abs < regular.length ? one(`[Lab Fansub] ${s.name} - ${two(abs + 1)} [1080p]`, 1_300_000_000, 70) : '');
}

/** @param {string} s */
const bstr = (s) => `${Buffer.byteLength(s)}:${s}`;
/** A .torrent holding a movie, a sample and a stray note, as a pack from a site would. */
export const packFiles = [
	['The.Lantern.Keepers.2031.1080p.WEB-DL.H264-HOLYARRS.mkv', 3_900_000_000],
	['Sample/sample.mkv', 52_000_000],
	['Torrent downloaded from lab.txt', 64]
];
const packTorrent = Buffer.from('d4:infod5:filesl' + packFiles.map(([p, n]) => `d6:lengthi${n}e4:pathl${String(p).split('/').map(bstr).join('')}ee`).join('') + 'e4:name' + bstr('The.Lantern.Keepers.2031.1080p.WEB-DL.H264-HOLYARRS') + '12:piece lengthi262144e6:pieces0:ee');

/** The same answer as a usenet Source gives it: NZB files, and nothing only a torrent has. @param {string} xml */
const asNewznab = (xml) =>
	xml.replace(/<torznab:attr name="(seeders|peers|infohash)" value="[^"]*"\/>/g, '')
		.replace(/\/(?:dl|pack)\/([0-9a-f]+)\.torrent"/g, '/nzb/$1.nzb"').replace(/\/books\/([a-z0-9-]+)\.torrent"/g, '/books/$1.nzb"')
		.replaceAll('application/x-bittorrent', 'application/x-nzb').replaceAll('torznab:attr', 'newznab:attr')
		.replace('xmlns:torznab="http://torznab.com/schemas/2015/feed"', 'xmlns:newznab="http://www.newznab.com/DTD/2010/feeds/attributes/"');

/** A readable NZB of one made-up article. @param {string} name */
const nzb = (name) => '<?xml version="1.0" encoding="UTF-8"?>\n<!DOCTYPE nzb PUBLIC "-//newzBin//DTD NZB 1.1//EN" "http://www.newzbin.com/DTD/nzb/nzb-1.1.dtd">\n' +
	`<nzb xmlns="http://www.newzbin.com/DTD/2003/nzb"><file poster="stand-in" date="1704067200" subject="&quot;${name}&quot; yEnc (1/1)">` +
	`<groups><group>alt.binaries.stand-in</group></groups><segments><segment bytes="1000" number="1">${name}@stand-in</segment></segments></file></nzb>`;

/**
 * Starts the fake Torznab Source and rss feed. The same Source under /usenet/api is a Newznab one, with NZB files.
 * Test controls: GET /asked lists every API call since the last /asked?clear=1, without the key, and what was answered;
 * /set?slow=N&retry=S answers the next N API calls with 429 (and Retry-After: S); /set?release=ID&files=PATH makes a
 * book Release's .torrent list what is in that folder, or that one file; /releases lists the book Releases.
 */
export function startIndexerFake() {
	/** @type {(Record<string, string | number> & { status: number })[]} */
	let asked = [];
	let slow = 0;
	let retry = '60';
	const indexer = createServer((req, res) => {
		const url = new URL(req.url ?? '/', 'http://x');
		const books = () => bookReleases.map((r) => ({ id: r.id, title: r.title, why: r.why, hash: bookTorrent(r).hash }));
		if (url.pathname === '/asked') {
			const all = asked;
			if (url.searchParams.has('clear')) asked = [];
			return send(res, 200, all);
		}
		if (url.pathname === '/releases') return send(res, 200, books());
		if (url.pathname === '/set') {
			slow = Number(url.searchParams.get('slow') ?? slow);
			retry = url.searchParams.get('retry') ?? retry;
			const id = url.searchParams.get('release');
			if (id) setBookFiles(id, url.searchParams.get('files') ?? '');
			return send(res, 200, id ? books().find((r) => r.id === id) : { slow, retry });
		}
		res.setHeader('Content-Type', 'application/xml');
		if (url.pathname.startsWith('/usenet/')) {
			const end = res.end.bind(res);
			res.end = (/** @type {any} */ xml) => end(typeof xml === 'string' ? asNewznab(xml) : xml);
		}
		const file = url.pathname.match(/^\/(?:books|nzb)\/([a-z0-9-]+)\.(torrent|nzb)$/);
		if (file) {
			const book = bookReleases.find((r) => r.id === file[1]);
			if (file[2] === 'nzb') return send(res, 200, nzb(file[1]), 'application/x-nzb');
			if (!book) return send(res, 404, 'no such file', 'text/plain');
			res.setHeader('Content-Type', 'application/x-bittorrent');
			res.end(bookTorrent(book).data);
			return;
		}
		// A site behind a bot check: a check page, as Cloudflare answers it.
		if (url.pathname.startsWith('/guarded/')) {
			res.writeHead(403, { 'Content-Type': 'text/html', 'Cf-Mitigated': 'challenge', Server: 'cloudflare' });
			res.end('<html><head><title>Just a moment...</title></head><body><script>window._cf_chl_opt={}</script></body></html>');
			return;
		}
		// A Jackett at /jackett: its sign-in page, and its list of sites set up there
		// (one, whose feed is this fake indexer). A wrong key gets 200 with an error, as Jackett answers.
		if (url.pathname === '/jackett/UI/Login') {
			res.setHeader('Content-Type', 'text/html');
			res.end('<html><head><title>Jackett</title></head><body>Jackett</body></html>');
			return;
		}
		if (url.pathname === '/jackett/api/v2.0/indexers/all/results/torznab/api') {
			if (url.searchParams.get('apikey') !== indexerKey) {
				res.end('<?xml version="1.0" encoding="UTF-8"?><error code="100" description="Invalid API Key" />');
				return;
			}
			res.end('<?xml version="1.0" encoding="UTF-8"?><indexers><indexer id="labsite" configured="true"><title>Lab Jackett Site</title><type>public</type>' +
				'<caps><categories><category id="2000" name="Movies"><subcat id="2040" name="Movies/HD"/></category><category id="5000" name="TV"/></categories></caps></indexer></indexers>');
			return;
		}
		if (url.pathname.startsWith('/pack/')) {
			res.setHeader('Content-Type', 'application/x-bittorrent');
			res.end(packTorrent);
			return;
		}
		if (url.pathname === '/rss') {
			res.end('<?xml version="1.0"?><rss version="2.0"><channel><title>lab</title>' +
				'<item><title>Lab.Movie.2024.1080p.WEB.H264-HOLYARRS</title><enclosure url="http://127.0.0.1/a.torrent" length="1000" type="application/x-bittorrent"/></item>' +
				'<item><title>Lab.Movie.2024.720p.WEB.H264-HOLYARRS</title><enclosure url="http://127.0.0.1/b.torrent" length="900" type="application/x-bittorrent"/></item>' +
				'</channel></rss>');
			return;
		}
		if (!allowKeylessIndexer && url.searchParams.get('apikey') !== indexerKey) {
			res.statusCode = 401;
			res.end('<error code="100" description="wrong key"/>');
			return;
		}
		const question = Object.fromEntries([...url.searchParams].filter(([k]) => k !== 'apikey'));
		asked.push({ path: url.pathname, ...question, status: slow > 0 ? 429 : 200 });
		if (slow > 0) {
			slow--;
			res.writeHead(429, { 'Retry-After': retry });
			res.end('<?xml version="1.0" encoding="UTF-8"?><error code="429" description="Request limit reached"/>');
			return;
		}
		// A movie search by IMDb id answers after a short wait (so Home can
		// show it running) with three made-up Releases: a 1080p and a 720p
		// web copy, and a cam copy the default Pick rules refuse. A search
		// with no words (the feed check) finds nothing.
		const t = url.searchParams.get('t');
		if (t === 'tvsearch') {
			// A show by its TVDB id (or name), a season and maybe an episode.
			const tvdb = Number(url.searchParams.get('tvdbid'));
			const q = squash(url.searchParams.get('q') ?? '');
			const s = fakeShows.find((x) => x.tvdb === tvdb) ?? fakeShows.find((x) => q && q.startsWith(squash(x.name)));
			const season = Number(url.searchParams.get('season') ?? '0');
			const ep = url.searchParams.get('ep');
			const items = !s ? '' : 'anime' in s ? animeReleasesFor(s, season, ep ? Number(ep) : null) : showReleasesFor(s, season, ep ? Number(ep) : null);
			setTimeout(() => res.end(`<?xml version="1.0"?><rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel><title>lab</title>${items}</channel></rss>`), s ? 1500 : 0);
			return;
		}
		// An album search: by artist and album, or words naming both.
		const words = squash(`${url.searchParams.get('artist') ?? ''}${url.searchParams.get('album') ?? ''}${url.searchParams.get('q') ?? ''}`);
		const artist = (t === 'music' || t === 'search') && words ? fakeArtists.find((a) => words.startsWith(squash(a.name))) : undefined;
		const album = artist?.albums.find((x) => words === squash(artist.name + x[1]));
		if (artist && album) {
			const items = albumReleasesFor(artist.name, album[1], String(album[4]).slice(0, 4));
			setTimeout(() => res.end(`<?xml version="1.0"?><rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel><title>lab</title>${items}</channel></rss>`), 1500);
			return;
		}
		// A book search, by author and title or by words.
		if (t === 'book' || t === 'search') {
			const cats = (url.searchParams.get('cat') ?? '').split(',').filter(Boolean).map(Number);
			const found = findBooks(['author', 'title', 'q'].map((k) => url.searchParams.get(k) ?? '').join(' '), cats).slice(0, Number(url.searchParams.get('limit') ?? 50));
			if (found.length || t === 'book') {
				res.end(`<?xml version="1.0"?><rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel><title>lab</title>${found.map(bookItem).join('')}</channel></rss>`);
				return;
			}
		}
		if (t === 'movie' || t === 'search') {
			const m = tmdbMovies.find((x) => x.imdb_id === `tt${url.searchParams.get('imdbid')}`) ??
				tmdbMovies.find((x) => url.searchParams.get('q') && squash(url.searchParams.get('q') ?? '').startsWith(squash(x.title)));
			const items = m ? releasesFor(m) : '';
			setTimeout(() => res.end(`<?xml version="1.0"?><rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel><title>lab</title>${items}</channel></rss>`), m ? searchDelayMs : 0);
			return;
		}
		res.end('<?xml version="1.0"?><caps><limits max="50"/><searching><search available="yes" supportedParams="q"/>' +
			'<movie-search available="yes" supportedParams="q,imdbid"/><tv-search available="yes" supportedParams="q,season,ep,tvdbid"/>' +
			'<music-search available="yes" supportedParams="q,artist,album"/>' +
			'<book-search available="yes" supportedParams="q,author,title"/></searching>' +
			'<categories><category id="2000"/><category id="3000" name="Audio"><subcat id="3030" name="Audio/Audiobook"/></category><category id="5000"/>' +
			'<category id="7000" name="Books"><subcat id="7020" name="Books/EBook"/></category></categories></caps>');
	});
	indexer.listen(indexerPort, '127.0.0.1');
	return indexer;
}
