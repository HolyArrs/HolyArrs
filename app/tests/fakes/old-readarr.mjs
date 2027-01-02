import { createServer } from 'node:http';
import { oldKey, oldReadarrAudioPort, oldReadarrEbookPort } from './ports.mjs';
import { send } from './http.mjs';

/**
 * Starts two fake Readarr v1 servers (ebook and audiobook) for move tests.
 * Tests can POST /_config { rootDir, bookFilePath, authorName, authorId, bookTitle, bookId, isbn }
 * to point the stand-in at freshly created files on disk.
 */
export function startOldReadarrFakes() {
	function makeServer(port, isEbook) {
		const state = {
			apiKey: isEbook ? oldKey : `${oldKey}-audio`,
			rootDir: isEbook ? '/old/ebooks' : '/old/audiobooks',
			bookFilePath: isEbook ? '/old/ebooks/Corin Falk/The Copper Meridian/The Copper Meridian.epub' : '/old/audiobooks/Corin Falk/The Copper Meridian/01 - The Copper Meridian.mp3',
			authorName: 'Corin Falk',
			authorId: 'au-corin-falk',
			bookTitle: 'The Copper Meridian',
			bookId: 'bk-copper-meridian',
			isbn: '9780000000091',
			asin: 'B0FAKE0091'
		};
		const srv = createServer((req, res) => {
			const url = new URL(req.url ?? '/', 'http://x');
			if (url.pathname === '/ping') return send(res, 200, { status: 'OK' });
			if (url.pathname === '/_config' && req.method === 'POST') {
				let raw = '';
				req.on('data', (c) => (raw += c));
				req.on('end', () => {
					try {
						Object.assign(state, JSON.parse(raw));
					} catch {
						// ignore invalid test config
					}
					send(res, 200, state);
				});
				return;
			}
			if (req.headers['x-api-key'] !== state.apiKey) return send(res, 401, {});
			const qName = isEbook ? 'EPUB' : 'MP3 Audiobook';
			const edFormat = isEbook ? 'Ebook' : 'Audiobook';
			const routes = {
				'/api/v1/system/status': { appName: 'Readarr', version: '0.4.12', migrationVersion: 45 },
				'/api/v1/rootfolder': [{ id: 1, path: state.rootDir, accessible: true }],
				'/api/v1/qualityprofile': [{ id: 1, name: qName, upgradeAllowed: true, cutoff: 1, items: [{ quality: { id: 1, name: qName }, items: [], allowed: true }], formatItems: [] }],
				'/api/v1/author': [{ id: 10, authorName: state.authorName, foreignAuthorId: state.authorId, monitored: true, qualityProfileId: 1, path: `${state.rootDir}/${state.authorName}`, rootFolderPath: state.rootDir, tags: [] }],
				'/api/v1/book': [{ id: 20, title: state.bookTitle, authorId: 10, foreignBookId: state.bookId, monitored: true, releaseDate: '2021-04-01T00:00:00Z', editions: [{ monitored: true, format: edFormat, isEbook, isbn13: state.isbn, asin: state.asin }] }],
				'/api/v1/bookfile': state.bookFilePath ? [{ id: 30, authorId: 10, bookId: 20, path: state.bookFilePath }] : [],
				'/api/v1/config/naming': { id: 1, renameBooks: true }
			};
			const ans = /** @type {Record<string, unknown>} */ (routes)[url.pathname];
			if (ans !== undefined) return send(res, 200, ans);
			return send(res, 200, []);
		});
		srv.listen(port, '127.0.0.1');
		return srv;
	}
	const ebook = makeServer(oldReadarrEbookPort, true);
	const audio = makeServer(oldReadarrAudioPort, false);
	return {
		close() {
			ebook.close();
			audio.close();
		}
	};
}
