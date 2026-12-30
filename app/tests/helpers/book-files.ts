import { spawnSync } from 'node:child_process';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const repo = join(dirname(fileURLToPath(import.meta.url)), '..', '..', '..');

/**
 * Writes made-up ebooks and audiobooks under dir, each set in a folder with its
 * name. The sets, one for each odd case, are listed in
 * app/backend/internal/importer/books/bookfiles/sets.go; none named writes all.
 */
export function writeBookFiles(dir: string, ...sets: string[]): void {
	const run = spawnSync('go', ['run', './app/backend/tools/bookfiles', dir, ...sets], { cwd: repo, encoding: 'utf8', env: { ...process.env, CGO_ENABLED: '0' } });
	if (run.status !== 0) throw new Error(`the book files were not written: ${run.error?.message ?? run.stderr}`);
}
