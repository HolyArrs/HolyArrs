import { afterEach, describe, expect, it } from 'vitest';
import { session, type Perm } from './session.svelte.ts';

describe('what someone may ask for', () => {
	afterEach(() => {
		session.s.role = 'member';
		session.s.perms = [];
	});
	it.each<[Perm[], boolean, boolean, boolean]>([
		[['ask'], true, true, true],
		[['ask_movies'], true, false, false],
		[['ask_shows'], false, true, false],
		[['ask_movies', 'ask_shows'], true, true, false],
		[['ask_four_k'], false, false, false]
	])('%j', (perms, movie, show, artist) => {
		session.s.role = 'member';
		session.s.perms = perms;
		expect(session.mayAsk).toEqual({ movie, show, artist });
		expect([session.mayAskPart('movies'), session.mayAskPart('shows'), session.mayAskPart('music')]).toEqual([movie, show, artist]);
		expect(session.asks).toBe(movie || show);
	});
	it('the owner asks for everything', () => {
		session.s.role = 'owner';
		expect(session.mayAsk).toEqual({ movie: true, show: true, artist: true });
	});
});
