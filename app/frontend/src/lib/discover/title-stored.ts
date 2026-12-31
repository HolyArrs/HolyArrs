// A show TMDB does not list, as the title page reads it: everything comes from its Library record, nothing is asked by TMDB id.
import { date } from '#lib/core/format.ts';
import { t } from '#lib/core/i18n/i18n.svelte.ts';
import type { AskBrief, TitleView } from '#lib/core/types.ts';
import { fromLibrary, type TitleDetails } from '#lib/metadata/index.ts';
import { readInfo, type InfoDetails } from '#lib/ui/title-info.ts';
import { lookupShowOf } from '#lib/ui/trusted-ids.ts';
import type { Standing } from './title-standing.svelte.ts';

/** The oldest request on it still open, as a looked-up show carries it. */
function openAsk(o: TitleView, me?: number): AskBrief | undefined {
	const a = (o.asks ?? []).filter((x) => x.state === 'asked' || x.state === 'approved').sort((x, y) => x.id - y.id)[0];
	return a && { id: a.id, state: a.state, state_label: a.state_label, mine: a.people.some((p) => p.id === me), people: a.people.length, seasons: a.seasons };
}

/** The waiting request gives way once the record lists it, open or closed. */
export function storedDetails(o: TitleView, me?: number, known: Standing = {}): TitleDetails {
	const waiting = known.ask && !(o.asks ?? []).some((x) => x.id === known.ask?.id) ? known.ask : undefined;
	// Not partial: that is a page waiting for the metadata server, and this one has all it will get.
	return { ...fromLibrary('show', '', o), partial: undefined, name: o.provider_name || o.name, network: o.show?.network, show: lookupShowOf(o), ...known, ask: openAsk(o, me) ?? waiting };
}

// The page names a status by TMDB's words.
const statuses: Record<string, string> = { running: 'Returning', ended: 'Ended', announced: 'Planned' };

export function storedInfo(o: TitleView): InfoDetails {
	const s = o.show;
	const last = s?.last_air_date?.slice(0, 10);
	return readInfo('show', '', {
		name: o.name,
		year: o.year,
		original_language: o.original_language,
		status: statuses[s?.status ?? ''] ?? s?.status,
		seasons: (s?.seasons ?? []).map((x) => ({ number: x.number, episode_count: x.episodes })),
		// Only the years are shown. An ended show with no last date keeps its one year, or it would read as still airing.
		dates: o.year && (s?.status !== 'ended' || last) ? { first_air: `${o.year}-01-01`, last_air: last } : undefined
	});
}

/** When it airs: the Library knows the day of the next episode, not its number. */
export function storedSchedule(o: TitleView): { label: string; value: string }[] {
	const s = o.show;
	return [
		...(s?.next_air_date ? [{ label: t('discover.titlePage.nextEpisode'), value: date(s.next_air_date) }] : []),
		...(s?.air_time ? [{ label: t('shows.page.airsAt'), value: s.time_zone ? `${s.air_time} (${s.time_zone})` : s.air_time }] : [])
	];
}
