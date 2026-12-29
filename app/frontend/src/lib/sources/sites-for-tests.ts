// The site list as the server sends it, for tests: the shipped cards, then the sites written into the server.
import { readFileSync } from 'node:fs';
import type { BuiltInSite, SiteAnswer } from './site-list.svelte.ts';

const read = (p: string) => readFileSync(new URL('../../../../backend/internal/sources/' + p, import.meta.url), 'utf8');

type Card = { id: string; name: string; about: string; languages: string[]; kinds: string[]; private: boolean; addresses: string[]; sign_in: { type: BuiltInSite['sign_in'] }; pacing: { gap_ms: number; per_hour: number; timeout_ms: number } };

export function shippedSites(): SiteAnswer {
	const cards: Card[] = JSON.parse(read('cards/cards.json')).cards;
	const go = read('sites_list.go');
	const coded = [...go.matchAll(/\{ID: "(\w+)", Name: "([^"]+)"(?:, URL: "([^"]+)")?(, Private: true)?, SignIn: "(\w+)", Kinds: \[\]string\{([^}]+)\}, GapMS: (\d+), PerHour: (\d+), TimeoutMS: (\d+)\}/g)].map((m) => ({
		id: m[1], name: m[2], url: m[3] ?? '', private: !!m[4], sign_in: m[5] as BuiltInSite['sign_in'], kinds: JSON.parse(`[${m[6]}]`), gap_ms: +m[7], per_hour: +m[8], timeout_ms: +m[9]
	}));
	return {
		sites: [...cards.map((c) => ({ id: c.id, name: c.name, url: c.addresses[0], private: c.private, sign_in: c.sign_in.type, kinds: c.kinds, ...c.pacing })), ...coded],
		facts: Object.fromEntries(cards.map((c) => [c.id, { about: c.about, languages: c.languages }]))
	};
}
