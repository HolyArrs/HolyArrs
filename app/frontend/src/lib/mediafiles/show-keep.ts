// HolyArrsDev: one model for a show's Keep up to date switch and its season and episode ticks. What is ticked is what
// is kept (and downloads); the switch says how much: Fully kept (every season after the specials, and new seasons),
// Partly kept (some ticked) or Not kept (nothing ticked). Upstream's switch was a separate on/off over the ticks, so
// ticked episodes waited until the show was switched on, and switching on ticked nothing. The server's own rules are
// unchanged (the old-app API keeps Sonarr's meaning); the show's page keeps the switch in line with the ticks.
import { api } from '#lib/core/api.ts';
import type { TitleView } from '#lib/core/types.ts';
import { keepLook, seasonLook } from './library-state.ts';

// Fully kept: the switch on, every season after the specials ticked with all its episodes, and new seasons kept.
// Not kept: every season (the specials too) and episode unticked, new seasons not kept, and the switch off. Files
// already there stay.
export async function keepWholeShow(t: TitleView, keep: boolean): Promise<void> {
	if (keep) await api.put(`/titles/${t.id}`, { keep_up_to_date: true, new_seasons: 'all', season_choice: 'all' });
	for (const x of t.show?.seasons ?? []) {
		if (x.dropped || (keep && x.number === 0)) continue;
		if (seasonLook(x) !== (keep ? 'on' : 'off') || x.keep_up_to_date !== keep) await api.put(`/titles/${t.id}/seasons/${x.number}`, { keep_up_to_date: keep });
	}
	if (!keep) await api.put(`/titles/${t.id}`, { keep_up_to_date: false, new_seasons: 'none', season_choice: 'none' });
}

// The switch after a tick, read from the show as it is now: on as soon as anything is ticked, so the ticks download;
// off (with new seasons not kept) once nothing is. Answers whether it changed anything.
export async function followTicks(t: TitleView): Promise<boolean> {
	const look = keepLook(t);
	if (look !== 'off' && !t.keep_up_to_date) {
		await api.put(`/titles/${t.id}`, { keep_up_to_date: true });
		return true;
	}
	if (look === 'off' && t.keep_up_to_date) {
		await api.put(`/titles/${t.id}`, { keep_up_to_date: false, new_seasons: 'none', season_choice: 'none' });
		return true;
	}
	return false;
}

// The switch's next step: Fully kept from Not kept or Partly kept (as a tickbox with a dash ticks everything), Not
// kept from Fully kept.
export const nextShowKeep = (t: TitleView): boolean => keepLook(t) !== 'on';

// The show's ticks as one string: per season its number, its switch and how many episodes are kept. When it changes
// for the same show, episode lists already loaded on its page are out of date (the main switch, the ⋯ menu, the season
// picker or another device changed whole seasons), so the page loads them again.
export function ticksKey(t: TitleView | null | undefined): string {
	if (!t || t.kind !== 'show') return '';
	return `${t.id}|${t.keep_up_to_date ? 1 : 0}|` + (t.show?.seasons ?? []).map((x) => `${x.number}:${x.keep_up_to_date ? 1 : 0}:${x.kept ?? 0}`).join(',');
}

// Whether two ticksKey strings are for the same show and differ.
export const ticksMoved = (now: string, was: string): boolean => !!now && !!was && now !== was && now.split('|')[0] === was.split('|')[0];

// A partly kept selection, taken before the show's switch moves to Fully kept or Not kept so the switch's Partly kept
// position can bring it back: the show's new-seasons and season choices, each season's switch and, for a season with
// only some episodes kept, which ones.
export type TickSnapshot = {
	newSeasons: string;
	seasonChoice?: string;
	seasons: { number: number; keep: boolean; episodes?: number[] }[];
};

export async function snapshotTicks(t: TitleView): Promise<TickSnapshot> {
	const seasons: TickSnapshot['seasons'] = [];
	for (const x of t.show?.seasons ?? []) {
		if (x.dropped) continue;
		const look = seasonLook(x);
		if (look !== 'part') {
			seasons.push({ number: x.number, keep: look === 'on' });
			continue;
		}
		const r = await api.get<{ episodes: { id: number; keep_up_to_date?: boolean }[] }>(`/titles/${t.id}/episodes?season=${x.number}`);
		seasons.push({ number: x.number, keep: true, episodes: (r.episodes ?? []).filter((e) => e.keep_up_to_date).map((e) => e.id) });
	}
	return { newSeasons: t.show?.new_seasons ?? 'none', seasonChoice: t.show?.season_choice, seasons };
}

// Puts a selection back: the show on with its earlier choices, each season ticked or unticked as it was, and a partly
// ticked season unticked then its episodes ticked one by one (each tick switches its season on again).
export async function restoreTicks(t: TitleView, snap: TickSnapshot): Promise<void> {
	await api.put(`/titles/${t.id}`, { keep_up_to_date: true, new_seasons: snap.newSeasons, ...(snap.seasonChoice ? { season_choice: snap.seasonChoice } : {}) });
	for (const x of snap.seasons) {
		await api.put(`/titles/${t.id}/seasons/${x.number}`, { keep_up_to_date: x.keep && !x.episodes });
		for (const id of x.episodes ?? []) await api.put(`/episodes/${id}`, { keep_up_to_date: true });
	}
}
