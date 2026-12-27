import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { render } from 'svelte/server';
import TidyFolders from './TidyFolders.svelte';

const page = readFileSync(new URL('../../routes/library/import/+page.svelte', import.meta.url), 'utf8');
const failed = [{ from: 'Heat (1995)/Heat (1995).nfo', why: 'this file belongs to a movie that is in the Library now, so it stays with it' }];

describe('Files a tidy or its undo left', () => {
	it('lists them with the reason, also when nothing else is left to tidy or undo', () => {
		const { body } = render(TidyFolders, { props: { folderId: 7, failed } });
		expect(body).toContain('data-testid="tidy-failed"');
		expect(body).toContain('Heat (1995)/Heat (1995).nfo');
		expect(body).toContain('so it stays with it');
	});
	it('shows no notice with nothing to say', () => {
		expect(render(TidyFolders, { props: { folderId: 7 } }).body).not.toContain('data-testid="tidy-notice"');
	});
	it('are kept by the page through the scan that follows, and cleared by any other scan or when another folder is picked', () => {
		expect(page).toMatch(/<TidyFolders [^\n]*bind:failed=\{tidyFailed\} onDone=\{\(\) => scan\('', folderId === plan\?\.library_folder_id\)\} \/>/);
		expect(page).toContain('if (!tidied) tidyFailed = [];');
	});
});
