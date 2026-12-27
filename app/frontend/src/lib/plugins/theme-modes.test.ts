import { expect, it } from 'vitest';
import { themeModes } from './view.ts';

// The sun and moon mark in a theme's window: a theme whose file is not known yet has no mark, not "dark only" (#3167).
it('says which modes a theme has, and nothing when they are not known', () => {
	const c = { bg: '#000000' };
	expect([{ light: c, dark: c }, { dark: c }, { light: c }, {}, undefined].map(themeModes)).toEqual(['both', 'dark', 'light', undefined, undefined]);
});
