// A person page's art: films with a poster/backdrop are shown without eager full-filmography
// Image() probing (which bypassed lazy IntersectionObserver loading and re-cloned state per image).
import { type PersonMovie } from '#lib/ui/people.ts';

export function createPersonArt() {
	let bad = $state<Record<string, true>>({});
	const artOf = (m: PersonMovie) => m.backdrop || m.poster || '';
	function probe(_m: PersonMovie) {
		// Intentionally a no-op: cards lazy-load through WideCard/IntersectionObserver.
	}
	function markBad(tmdb: string) {
		if (!tmdb || bad[tmdb]) return;
		bad = { ...bad, [tmdb]: true };
	}
	const withArt = (list: PersonMovie[] | undefined) => (list ?? []).filter((m) => artOf(m) && !bad[m.ids.tmdb]);

	return {
		probe,
		markBad,
		withArt
	};
}
