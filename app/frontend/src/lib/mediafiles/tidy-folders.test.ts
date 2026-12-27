import { describe, expect, it } from 'vitest';
import { render } from 'svelte/server';
import TidyFolders from './TidyFolders.svelte';
import { tidyReasons } from './organise.ts';

const stays = 'this file belongs to a movie that is in the Library now, so it stays with it';
const gone = 'this file is no longer where the tidy put it, so there is nothing to put back';
const left = [
	{ from: 'Heat (1995)/Heat (1995).nfo', why: stays },
	{ from: 'Ronin (1998)/Ronin (1998).mkv', why: gone },
	{ from: 'Heat (1995)/Heat (1995).en.srt', why: stays }
];

describe('what a tidy or an undo left where it is', () => {
	it('puts the files under each reason once, in the order they came', () => {
		expect(tidyReasons(left)).toEqual([
			{ why: stays, files: [left[0].from, left[2].from] },
			{ why: gone, files: [left[1].from] }
		]);
		expect(tidyReasons([])).toEqual([]);
	});

	// The scan after an undo builds this part anew; the list has to survive that, also with nothing left to tidy or undo.
	it('is still there after the scan, with nothing left to tidy or undo', () => {
		const { body } = render(TidyFolders, { props: { folderId: 1, failed: left } });
		expect(body).toContain('data-testid="tidy-failed"');
		expect(body.split(stays).length).toBe(2);
		for (const f of left) expect(body).toContain(f.from);
		expect(body).not.toContain('<button');
	});

	it('folds a long list and shows nothing without one', () => {
		const many = Array.from({ length: 6 }, (_, i) => ({ from: `Movie ${i}/Movie ${i}.mkv`, why: stays }));
		expect(render(TidyFolders, { props: { folderId: 1, failed: many } }).body).not.toMatch(/<details[^>]* open/);
		expect(render(TidyFolders, { props: { folderId: 1, failed: left } }).body).toMatch(/<details[^>]* open/);
		expect(render(TidyFolders, { props: { folderId: 1 } }).body).not.toContain('tidy-notice');
	});
});
