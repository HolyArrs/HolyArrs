// Why a download waits for a decision, in one line: its details and its row on the Downloads page say the same.
import { t } from '#lib/core/i18n/i18n.svelte.ts';
import { serverWords } from '#lib/core/i18n/server-words.ts';
import serverLines from '#lib/core/i18n/messages/en/server-lines.json';
import { plainReason } from '../core/plain.ts';
import type { Decision, DownloadRow } from '../core/types.ts';
import { noMatchKind, reasonKind, reasonWords, refusedLine } from './decision-fix.ts';
import { whyWords } from './downloaders.ts';
import { cap } from './history-lines.ts';
import { showsReview } from './sections.ts';

// The decision API capitalizes the stored line and adds a full stop. Only this refusal replaces the tag advice.
export const pausedRetry = cap(serverLines['server.downloads.this-earlier-torrent-is-still-paused']) + '.';

// Set edition only for an edition refusal; a file refused in place of the copy points to another Version.
export function reasonLine(d: Decision): string {
	if (d.reading) return t('downloads.dp.readingFolder');
	const k = reasonKind(d);
	if (k === 'edition') return t('downloads.dp.editionUnknown');
	if (k === 'copy') return t('downloads.dp.copyInPlace');
	// A file missing from the download says so, as Sonarr and Lidarr do; it is never blamed on another app.
	if (k === 'taken' && !d.reason) return whyWords(d);
	if (d.why === 'link_refused' && d.reason) return serverWords(d.reason.replace(/^not sent: /, ''));
	if (k === 'nomatch') {
		const m = noMatchKind(d.reason);
		return t(m === 'episode' ? 'downloads.dp.noMatchEpisode' : m === 'track' ? 'downloads.dp.noMatchTrack' : 'downloads.dp.noMatchMovie');
	}
	// The server line, in the picked language (server-lines.json), names the refused file.
	if (k === 'refused') return refusedLine(d.reason);
	const r = d.reason ? reasonWords(plainReason(d.reason).text) : '';
	return r || whyWords(d);
}

/** The one reason a row shows for its decisions. Empty when the files of a pack stopped on different reasons and an import is among them: the row then says Import blocked. */
export function reviewReason(ds: Decision[]): string {
	const lines = new Set(ds.map(reasonLine));
	if (lines.size > 1 && ds.some((d) => d.why === 'conflict')) return '';
	return [...lines][0] ?? '';
}

/** The row with its open decisions: it reads as Review and says why. */
export function inReview(r: DownloadRow, ds: Decision[] | undefined): DownloadRow {
	if (!ds?.length) return r;
	if (showsReview(r, true)) return { ...r, phase: 'needs_a_decision', label: t('downloads.status.review'), reviewWhy: reviewReason(ds) };
	return r.phase === 'needs_a_decision' ? { ...r, reviewWhy: reviewReason(ds) } : r;
}
