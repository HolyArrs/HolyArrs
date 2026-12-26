import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('../core/trailer/autoplay.svelte.ts', () => ({ prefetchArtistVideo: () => {}, watchArtistVideo: () => () => {} }));

const { artistOfHref, installArtistVideoPrefetch } = await import('./artist-video-prefetch.ts');

afterEach(() => vi.unstubAllGlobals());

describe('artistOfHref', () => {
	it('reads the artist from page links, with or without a base', () => {
		expect(artistOfHref('/music/artist/48262E82-db9f-4a92-b650-dfef979b73ec')).toBe('48262e82-db9f-4a92-b650-dfef979b73ec');
		expect(artistOfHref('/holyarrs/music/artist/48262e82-db9f-4a92-b650-dfef979b73ec?from=explore')).toBe('48262e82-db9f-4a92-b650-dfef979b73ec');
	});
	it('ignores other links', () => {
		expect(artistOfHref('/music/album/48262e82-db9f-4a92-b650-dfef979b73ec')).toBeNull();
		expect(artistOfHref('/music/artist/nope')).toBeNull();
		expect(artistOfHref(null)).toBeNull();
	});
});

describe('installArtistVideoPrefetch', () => {
	it('cancels a queued rAF on cleanup and ignores non-element mutations', () => {
		let moCb: ((records: MutationRecord[]) => void) | null = null;
		let rafCb: FrameRequestCallback | null = null;
		const cancel = vi.fn();
		vi.stubGlobal('window', { addEventListener: () => {}, removeEventListener: () => {} });
		vi.stubGlobal('document', { body: {}, querySelectorAll: () => [] });
		vi.stubGlobal('MutationObserver', class {
			constructor(cb: (records: MutationRecord[]) => void) { moCb = cb; }
			observe() {}
			disconnect() {}
		});
		vi.stubGlobal('requestAnimationFrame', (cb: FrameRequestCallback) => { rafCb = cb; return 99; });
		vi.stubGlobal('cancelAnimationFrame', cancel);
		const stop = installArtistVideoPrefetch();
		moCb!([{ addedNodes: [{ nodeType: 3 }], removedNodes: [] } as unknown as MutationRecord]);
		expect(rafCb).toBeNull();
		moCb!([{ addedNodes: [{ nodeType: 1, tagName: 'A', childElementCount: 0, isConnected: true, getAttribute: () => null }], removedNodes: [] } as unknown as MutationRecord]);
		expect(rafCb).not.toBeNull();
		stop();
		expect(cancel).toHaveBeenCalledWith(99);
	});
});
