// What the Games screens call a game's and a download's state.
import { t } from '#lib/core/i18n/i18n.svelte.ts';
import type { Game, GameDownload } from './api.ts';

export type Tone = 'ok' | 'info' | 'wait' | 'fail' | 'idle';

/** A game's state in words, with the tone of its pill. A download in flight names its percent. */
export function gameState(g: Pick<Game, 'state' | 'auto_search'> & { download?: GameDownload }): { label: string; tone: Tone } {
	if (g.state === 'have') return { label: t('games.state.have'), tone: 'ok' };
	if (g.state === 'downloading') {
		const d = g.download;
		if (d?.state === 'placing') return { label: t('games.state.placing'), tone: 'info' };
		const pct = d ? Math.round((d.progress ?? 0) * 100) : 0;
		return { label: pct > 0 ? t('games.state.downloadingPct', { n: pct }) : t('games.state.downloading'), tone: 'info' };
	}
	return g.auto_search ? { label: t('games.state.looking'), tone: 'wait' } : { label: t('games.state.notLooking'), tone: 'idle' };
}

/** A download's state in words. */
export function downloadState(d: GameDownload): string {
	switch (d.state) {
		case 'sent':
			return t('games.dl.sent');
		case 'downloading':
			return t('games.dl.downloading', { n: Math.round(d.progress * 100) });
		case 'placing':
			return t('games.dl.placing');
		case 'placed':
			return t('games.dl.placed');
		case 'failed':
			return t('games.dl.failed');
	}
	return d.state;
}

/** The first letters of a name, for a game with no cover. */
export function initials(name: string): string {
	return name
		.split(/\s+/)
		.filter((w) => /^[\p{L}\p{N}]/u.test(w))
		.slice(0, 2)
		.map((w) => w[0].toUpperCase())
		.join('');
}
