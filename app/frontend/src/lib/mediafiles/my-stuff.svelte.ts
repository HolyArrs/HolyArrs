// My Stuff: the titles the person follows, requested or watched. The filter's choice is remembered on this device.
import { untrack } from 'svelte';
import { api } from '../core/api.ts';
import { linkedPeople } from './library-view.ts';
import type { TitleView } from '../core/types.ts';
import { refreshWatched, watchedNow } from './watched.svelte.ts';

const key = 'holyarrs.library.mine';

function remembersMine(): boolean {
	try {
		return localStorage.getItem(key) === '1';
	} catch {
		return false;
	}
}

export function rememberMine(on: boolean): void {
	try {
		localStorage.setItem(key, on ? '1' : '0');
	} catch {
		// Remembering is optional when storage is unavailable.
	}
}

/** What the Library's Watched and My Stuff filters read. Call while the page starts; restore turns My Stuff back on when it was left on. */
export function createLibraryMarks(me: () => number | undefined, seesAnyone: () => boolean, restore: () => void) {
	let followed = $state<Set<number> | null>(null);
	// Titles anybody watched, for the owner's and admins' filter; null while watch history is off or unread.
	let anyone = $state<Set<number> | null>(null);
	const test = (t: TitleView) => followed!.has(t.id) || watchedNow.ix.movies.has(t.id) || !!watchedNow.ix.shows[t.id] || linkedPeople(t).some((p) => p.id === me());
	$effect(() => {
		untrack(() => {
			void refreshWatched();
			void api.get<{ follows: { title_id?: number }[] }>('/my/follows').then((r) => (followed = new Set((r.follows ?? []).flatMap((f) => (f.title_id ? [f.title_id] : [])))), () => {});
			// An address that already names its own filters is shown as it is.
			const plain = [...new URLSearchParams(location.search).keys()].every((k) => ['kind', 'sort', 'dir', 'group', 'missing', 'layout'].includes(k));
			if (plain && remembersMine()) restore();
		});
	});
	// Read at most once a minute.
	let anyoneAt = 0;
	$effect(() => {
		if (!seesAnyone() || Date.now() - anyoneAt < 60_000) return;
		anyoneAt = Date.now();
		void api.get<{ enabled: boolean; titles: number[] }>('/library/watched-by-anyone').then((r) => (anyone = r.enabled ? new Set(r.titles ?? []) : null), () => {});
	});
	return {
		get mine() {
			return followed ? test : undefined;
		},
		get anyone() {
			return anyone;
		}
	};
}
