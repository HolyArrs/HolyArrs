import { createServer } from 'node:http';
import { oldKey, oldLazyLibrarianPort } from './ports.mjs';
import { send } from './http.mjs';

/**
 * Starts a fake LazyLibrarian server for move tests.
 * Tests can POST /_config { rootDir, bookFile, audioFile, authorName, authorId, bookTitle, bookId, isbn }
 * to point the stand-in at freshly created files on disk.
 */
export function startOldLazyLibrarianFake() {
	const state = {
		rootDir: '/old/lazylibrarian',
		bookFile: '/old/lazylibrarian/Corin Falk/The Brass Compass/The Brass Compass.epub',
		audioFile: '/old/lazylibrarian/Corin Falk/The Brass Compass/01 - The Brass Compass.mp3',
		authorName: 'Corin Falk',
		authorId: 'au-corin-falk',
		bookTitle: 'The Brass Compass',
		bookId: 'bk-brass-compass',
		isbn: '9780000000092'
	};
	const srv = createServer((req, res) => {
		const url = new URL(req.url ?? '/', 'http://x');
		if (url.pathname === '/') {
			res.writeHead(200, { 'Content-Type': 'text/html' });
			res.end('<html><title>LazyLibrarian</title></html>');
			return;
		}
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
		if (url.searchParams.get('apikey') !== oldKey) {
			return send(res, 200, 'Invalid api key');
		}
		switch (url.searchParams.get('cmd')) {
			case 'getVersion':
				return send(res, 200, { install_type: 'git', current_version: '2026.12' });
			case 'getIndex':
				return send(res, 200, [{ AuthorID: state.authorId, AuthorName: state.authorName, Status: 'Active' }]);
			case 'getAllBooks':
				return send(res, 200, [{
					BookID: state.bookId,
					BookName: state.bookTitle,
					AuthorID: state.authorId,
					AuthorName: state.authorName,
					BookIsbn: state.isbn,
					BookDate: '2023',
					Status: 'Have',
					AudioStatus: 'Have',
					BookFile: state.bookFile,
					AudioFile: state.audioFile
				}]);
			case 'readCFG': {
				const name = url.searchParams.get('name');
				if (name === 'EBOOK_DIR' || name === 'AUDIO_DIR') return send(res, 200, state.rootDir);
				return send(res, 200, '');
			}
			default:
				return send(res, 200, []);
		}
	});
	srv.listen(oldLazyLibrarianPort, '127.0.0.1');
	return srv;
}
