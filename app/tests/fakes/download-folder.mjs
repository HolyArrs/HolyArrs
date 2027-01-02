// What a fake Downloader puts on the disk: copies of a folder of files, all of
// them or only the first ones, as a download that is not done yet leaves them.
import { copyFileSync, mkdirSync, readdirSync, rmSync, statSync, truncateSync } from 'node:fs';
import { dirname } from 'node:path';

/** @typedef {{ from: string, to: string, size: number }} Copy a file, and where it is written */

/**
 * copyFiles writes the first count files; with half, also the first half of the next one.
 * A file that is there in full already is left as it is.
 * @param {Copy[]} files @param {number} count @param {boolean} [half]
 */
export function copyFiles(files, count, half) {
	files.slice(0, half ? count + 1 : count).forEach((f, i) => {
		if (statSync(f.to, { throwIfNoEntry: false })?.size === f.size) return;
		mkdirSync(dirname(f.to), { recursive: true });
		copyFileSync(f.from, f.to);
		if (i === count) truncateSync(f.to, Math.floor(f.size / 2));
	});
}

/** removeFiles takes the files away again, and every folder under root that is empty then. @param {Copy[]} files @param {string} root */
export function removeFiles(files, root) {
	for (const f of files) {
		rmSync(f.to, { force: true });
		for (let dir = dirname(f.to); dir.startsWith(`${root}/`); dir = dirname(dir)) {
			if (statSync(dir, { throwIfNoEntry: false }) && readdirSync(dir).length) break;
			rmSync(dir, { recursive: true, force: true });
		}
	}
}
