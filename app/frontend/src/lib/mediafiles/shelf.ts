// Phones have no side menu: the Library page itself switches between Movies, TV shows, Music and Books.
import type { ShelfKind } from './last-kind.ts';

/** The kinds this person can open: parts that are off are left out, and Music and Books for a Kid. */
export function shelfKinds(on: (part: 'movies' | 'shows' | 'music' | 'books') => boolean, kid: boolean): ShelfKind[] {
	const all = [['movie', 'movies'], ['show', 'shows'], ['artist', 'music'], ['book', 'books']] as const;
	return all.filter(([kind, part]) => on(part) && !((kind === 'artist' || kind === 'book') && kid)).map(([kind]) => kind);
}
