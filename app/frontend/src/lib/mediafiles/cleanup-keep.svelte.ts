// HolyArrsDev: a title's clean-up Keep (no clean-up rule ever picks it) and the day a rule makes it leave, shared by the
// title page's broom button (CleanupKeepButton) and the "Leaves on" badge (LeavingBadge), so switching Keep on clears
// the badge at once. One title at a time: the one whose page is open.
import { api, message } from '#lib/core/api.ts';
import { t } from '#lib/core/i18n/i18n.svelte.ts';
import { toasts } from '#lib/core/toasts.svelte.ts';

export type CleanupKeepInfo = { keep: boolean; leaves_at: string | null };

export const cleanupKeep = $state<{ id: number; info: CleanupKeepInfo | null; busy: boolean }>({ id: 0, info: null, busy: false });

let asking = 0;

/** Reads the title's Keep and leave day, once per title however many parts of the page show it. */
export function loadCleanupKeep(id: number): void {
	if (cleanupKeep.id === id && (cleanupKeep.info || asking === id)) return;
	cleanupKeep.id = id;
	cleanupKeep.info = null;
	asking = id;
	void api.get<CleanupKeepInfo>(`/titles/${id}/keep`).then(
		(r) => {
			if (cleanupKeep.id === id) cleanupKeep.info = r;
		},
		() => {}
	).finally(() => {
		if (asking === id) asking = 0;
	});
}

/** Switches the title's Keep (owners and admins), with the same notes the old tick box gave. */
export async function setCleanupKeep(id: number, keep: boolean): Promise<void> {
	if (cleanupKeep.busy) return;
	cleanupKeep.busy = true;
	try {
		await api.put(`/titles/${id}/keep`, { keep });
		if (cleanupKeep.id === id) cleanupKeep.info = { keep, leaves_at: keep ? null : (cleanupKeep.info?.leaves_at ?? null) };
		toasts.push(t(keep ? 'mediafiles.cleanup.kept' : 'mediafiles.cleanup.unkept'), 'ok');
	} catch (e) {
		toasts.push(t('mediafiles.cleanup.saveFailed'), 'fail', { body: message(e) });
	} finally {
		cleanupKeep.busy = false;
	}
}
