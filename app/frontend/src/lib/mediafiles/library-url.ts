// Reads the Library's filters from the page address; odd values fall back to the defaults.
import { copyCodecs } from './copies.ts';
import { filters, type Filter } from './library.ts';
import type { FilterState, Kept } from './table.ts';

export function readFilter(p: Pick<URLSearchParams, 'get'>): FilterState {
	const status = p.get('show') as Filter;
	const kept = p.get('kept') as Kept;
	const asker = p.get('requester');
	const series = Number(p.get('series'));
	const folder = Number(/^[1-9]\d*$/.test(p.get('folder') ?? '') ? p.get('folder') : 0);
	// Codecs are known for movies only; subtitles for movies and TV shows (never Music).
	const k = p.get('kind');
	const codec = p.get('codec') ?? '';
	const resolution = Number(p.get('resolution'));
	return {
		folder: Number.isSafeInteger(folder) ? folder : 0,
		codec: k === 'movie' && codec !== 'all' && (copyCodecs as readonly string[]).includes(codec) ? codec : '',
		resolution: (k === 'movie' || k === 'show') && Number.isSafeInteger(resolution) && resolution > 0 ? resolution : 0,
		subs: (k === 'movie' || k === 'show') && p.get('subs') === 'missing',
		watched: k !== 'artist' && p.get('watched') === 'anyone',
		copies: k !== 'artist' && p.get('copies') === '1',
		status: filters.some(([f]) => f === status) ? status : 'all',
		kept: kept === 'on' || kept === 'off' || kept === 'later' ? kept : 'any',
		asker: asker === 'me' || (asker && /^[1-9]\d*$/.test(asker)) ? asker : 'anyone',
		series: Number.isSafeInteger(series) && series > 0 ? series : 0
	};
}
