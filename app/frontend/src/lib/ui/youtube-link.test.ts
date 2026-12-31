import { render } from 'svelte/server';
import { afterEach, describe, expect, it, vi } from 'vitest';
import TitleTrailers from '../discover/TitleTrailers.svelte';
import { session } from '../core/session.svelte.ts';
import YouTubeLink from './YouTubeLink.svelte';

afterEach(() => vi.restoreAllMocks());

describe('YouTubeLink', () => {
	it('opens the video on YouTube in a new window and says so', () => {
		const { body } = render(YouTubeLink, { props: { videoKey: 'dQw4w9WgXcQ', name: 'Dune official trailer' } });
		expect(body).toContain('href="https://www.youtube.com/watch?v=dQw4w9WgXcQ"');
		expect(body).toContain('target="_blank" rel="noopener noreferrer"');
		expect(body).toContain('aria-label="Open Dune official trailer on YouTube in a new window"');
	});
	it('draws nothing without a real video id', () => {
		for (const videoKey of [undefined, '', 'bad key!!!!']) expect(render(YouTubeLink, { props: { videoKey, name: 'x' } }).body).not.toContain('<a');
	});
	it('draws nothing for a Kid account', () => {
		vi.spyOn(session, 'kid', 'get').mockReturnValue(true);
		expect(render(YouTubeLink, { props: { videoKey: 'dQw4w9WgXcQ', name: 'x' } }).body).not.toContain('<a');
	});
});

describe("a title's trailer row", () => {
	it('has one link per trailer, never inside the play button', () => {
		const videos = [
			{ key: 'teaserEN01', name: 'First look', type: 'Teaser' },
			{ key: 'officialEN1', name: 'Official trailer', type: 'Trailer', official: true }
		];
		const { body } = render(TitleTrailers, { props: { kind: 'movie', tmdb: '1', title: 'Dune', videos } });
		expect([...body.matchAll(/watch\?v=([\w-]+)/g)].map((m) => m[1])).toEqual(['officialEN1', 'teaserEN01']);
		for (const b of body.match(/<button[\s\S]*?<\/button>/g) ?? []) expect(b).not.toContain('<a');
	});
});
