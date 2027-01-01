import { describe, expect, it } from 'vitest';
import { toggleArt, skipReason, type ArtKind } from './local-files.ts';

const order: ArtKind[] = ['poster', 'fanart', 'banner', 'clearlogo', 'season_poster', 'episode_thumb'];

describe('local files', () => {
	it('keeps artwork in the page order when one is turned on or off', () => {
		expect(toggleArt(['fanart'], 'poster', true, order)).toEqual(['poster', 'fanart']);
		expect(toggleArt(['poster', 'fanart'], 'poster', false, order)).toEqual(['fanart']);
		expect(toggleArt(['poster'], 'poster', true, order)).toEqual(['poster']);
	});
	it('shows an unknown reason code as it is', () => {
		expect(skipReason('something_new')).toBe('something_new');
	});
});
