import { expect } from '@playwright/test';
import { spawnSync } from 'node:child_process';
import { cpSync, readdirSync, rmSync, utimesSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import type { Call } from './api.ts';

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

/** The files in a folder, without the mark HolyArrs keeps to know a drive again. */
export const filesIn = (dir: string) => readdirSync(dir, { recursive: true, withFileTypes: true }).filter((e) => e.isFile() && !e.name.startsWith('.holyarrs-folder-')).map((e) => join(e.parentPath, e.name)).sort();

/** Dates the files of a folder an hour back, as files that are done being copied. */
export function settle(dir: string): void {
	const then = new Date(Date.now() - 3_600_000);
	for (const f of filesIn(dir)) utimesSync(f, then, then);
}

/** Waits for a Job to end well. */
export async function jobDone(call: Call, id: number): Promise<void> {
	await expect.poll(async () => ((await (await call('GET', `/jobs/${id}`)).json()) as { State: string }).State, { timeout: 60_000 }).toBe('done');
}

/**
 * Puts a set of made-up files into dir, a books folder of the Library, and
 * brings its folders in, each as the book named for it.
 */
export async function bringInBooks(call: Call, dir: string, set: string, books: Record<string, string>): Promise<void> {
	const made = `${dir}-made`;
	writeBookFiles(made, set);
	settle(made);
	cpSync(join(made, set), dir, { recursive: true, preserveTimestamps: true });
	rmSync(made, { recursive: true, force: true });
	const { library_folders } = (await (await call('GET', '/library-folders')).json()) as { library_folders: { id: number; path: string }[] };
	const r = await call('POST', `/library-folders/${library_folders.find((f) => f.path === dir)!.id}/adopt`, { folders: Object.entries(books).map(([folder, id]) => ({ folder, id: `holyarrs:${id}` })) });
	expect(r.ok(), await r.text()).toBe(true);
	await jobDone(call, ((await r.json()) as { job_id: number }).job_id);
}
