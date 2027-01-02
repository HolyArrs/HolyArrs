import { untrack } from 'svelte';
import { SvelteSet } from 'svelte/reactivity';
import { api } from '#lib/core/api.ts';
import type { SeasonSummary } from '#lib/core/types.ts';
import type { SheetEpisode } from '#lib/shows/index.ts';
import { seasonMarks, staleSeasons } from './season-marks.ts';

interface ListsInput {
	id: number | undefined;
	seasons: SeasonSummary[] | undefined;
	// Bumped when files changed in a way the season counts may not show (a replaced file, a new name).
	rev: number;
	manage: boolean;
	// The season the season tools show, open in the list or not.
	tools?: number;
}

// The Library tab's season lists. Seasons start closed; each one opened loads its episodes (with files),
// and stays in step with the title record after that: files matched, undone, rescanned, renamed, imported
// or removed, from this page or anywhere else (#1323). Open seasons reload in place; closed ones load fresh when opened.
export class SeasonLists {
	eps = $state<Record<number, SheetEpisode[]>>({});
	readonly open = new SvelteSet<number>();
	readonly failed = new SvelteSet<number>();
	#in: () => ListsInput;

	constructor(input: () => ListsInput) {
		this.#in = input;
		let before = new Map<number, string>();
		let beforeFor = 0;
		$effect(() => {
			const a = input();
			const marks = seasonMarks(a.seasons, a.rev);
			untrack(() => {
				// Another title: nothing of the old one carries over.
				const stale = beforeFor === a.id ? staleSeasons(before, marks) : [];
				before = marks;
				beforeFor = a.id ?? 0;
				if (a.id && stale.length) this.refresh(a.id, stale);
			});
		});
	}

	async load(id: number, n: number) {
		try {
			const r = await api.get<{ episodes: SheetEpisode[] }>(`/titles/${id}/episodes?season=${n}&files=1${this.#in().manage ? '&points=1' : ''}`);
			this.eps = { ...this.eps, [n]: r.episodes ?? [] };
			this.failed.delete(n);
		} catch {
			// Left unset, so opening it again (or Retry) asks once more.
			this.failed.add(n);
		}
	}

	toggle(id: number, n: number) {
		if (this.open.has(n)) return void this.open.delete(n);
		this.open.add(n);
		if (!this.eps[n]) void this.load(id, n);
	}

	// Reloads the seasons on screen and drops what the others hold.
	refresh(id: number, seasons: number[]) {
		const keep = { ...this.eps };
		const tools = this.#in().tools;
		const shown = (n: number) => this.open.has(n) || n === tools;
		for (const n of seasons) if (!shown(n)) delete keep[n];
		this.eps = keep;
		for (const n of seasons) if (shown(n)) void this.load(id, n);
	}
}
