// The words for the three ready-made music sets on the artist page. Their
// names are fixed but their steps can be edited, so an edited set is worded
// by what it now allows (#2209).
import type { PickRulesView } from '#lib/core/types.ts';
import { t } from '#lib/core/i18n/i18n.svelte.ts';
import { stepLabel } from '#lib/downloads/index.ts';

type Ready = { short: () => string; hint: () => string; allowed: string[]; goodEnough: string };

// Keyed by the names as the server sends them; allowed and goodEnough are each set as shipped.
const ready: Record<string, Ready> = {
	'Any music': { short: () => t('music.any'), hint: () => t('music.anyQualityUpTo'), allowed: ['lossy_low', 'lossy_mid', 'lossy_high', 'lossless', 'lossless_hires'], goodEnough: 'lossless' },
	'Lossy 320 or V0': { short: () => t('music.lossy'), hint: () => t('music.mp3320OrV0'), allowed: ['lossy_mid', 'lossy_high'], goodEnough: 'lossy_high' },
	'Lossless first': { short: () => t('music.lossless'), hint: () => t('music.flacMp3320Until'), allowed: ['lossy_high', 'lossless', 'lossless_hires'], goodEnough: 'lossless' }
};

/** The button's word and the line under Quality; undefined for a set that isn't a ready-made music set. */
export function readyWords(r: Pick<PickRulesView, 'name' | 'allowed' | 'good_enough_at'>): { short: string; hint: string; edited?: boolean } | undefined {
	const s = ready[r.name];
	if (!s) return undefined;
	const allowed = r.allowed;
	if (!allowed || (allowed.join() === s.allowed.join() && r.good_enough_at === s.goodEnough)) return { short: s.short(), hint: s.hint() };
	const lossless = allowed.some((q) => q.startsWith('lossless'));
	const lossy = allowed.some((q) => q.startsWith('lossy'));
	// The shipped word stays while it still fits.
	const word = !lossless ? t('music.lossy') : !lossy ? t('music.lossless') : r.name === 'Lossy 320 or V0' ? t('music.any') : s.short();
	return {
		edited: true,
		short: t('music.setEdited', { name: word }),
		hint: t('music.allowsGoodEnough', { steps: allowed.map(stepLabel).join(' · '), step: stepLabel(r.good_enough_at ?? '') })
	};
}
