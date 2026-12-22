// The Library page's actions on several titles: run one call per title and say how it went.
import { api, message } from '../core/api.ts';
import { appLocale, t as tr } from '../core/i18n/i18n.svelte.ts';
import { plainReason } from '../core/plain.ts';
import { session } from '../core/session.svelte.ts';
import { toasts } from '../core/toasts.svelte.ts';
import type { TitleView } from '../core/types.ts';
import type { MenuItem } from '../ui/Menu.svelte';
import type { RelinkResult } from './bulk.ts';
import type { Kind } from './library.ts';

/** Runs run for each id in turn and answers how many failed. */
export async function eachTitle(ids: number[], run: (id: number) => Promise<unknown>): Promise<number> {
	let failed = 0;
	for (const id of ids) {
		try {
			await run(id);
		} catch {
			failed++;
		}
	}
	return failed;
}

// The most titles the server takes in one call.
const keepPart = 1000;

/** Keeps the titles from every clean-up rule, or lets rules pick them again, and answers how many failed. */
export async function keepFromCleanup(ids: number[], keep: boolean, send = (body: { ids: number[]; keep: boolean }) => api.post<{ applied: number }>('/titles/keep', body)): Promise<number> {
	let failed = 0;
	for (let i = 0; i < ids.length; i += keepPart) {
		const part = ids.slice(i, i + keepPart);
		try {
			failed += part.length - (await send({ ids: part, keep })).applied;
		} catch {
			failed += part.length;
		}
	}
	return failed;
}

/** Says how action went on total titles, failed of them failing. */
export function bulkReport(action: string, failed: number, total: number, note?: string, vars: Record<string, string> = {}) {
	const base = `library.report.${action}`;
	if (failed) toasts.push(tr(`${base}.${total === 1 ? 'partOne' : 'partMany'}`, { ok: total - failed, total, ...vars }), 'info', { body: tr('library.report.failedBody', { n: failed }) });
	else toasts.push(tr(`${base}.${total === 1 ? 'one' : 'many'}`, { n: total.toLocaleString(appLocale()), ...vars }), 'ok', note ? { body: note } : undefined);
}

/** The select bar's Clean-up entries. Rules only pick movies and shows, and only the owner and admins keep a title from them. */
export function cleanupMenu(kind: Kind, picked: { id: number; kind: string }[], busy: boolean, setBusy: (on: boolean) => void): MenuItem[] {
	if (kind === 'artist' || !session.can('users')) return [];
	const ids = picked.filter((t) => t.kind !== 'artist').map((t) => t.id);
	const run = async (keep: boolean) => {
		setBusy(true);
		const failed = await keepFromCleanup(ids, keep);
		setBusy(false);
		bulkReport(keep ? 'neverCleanUp' : 'allowCleanUp', failed, ids.length);
	};
	const disabled = busy || !ids.length;
	return [
		{ label: tr('mediafiles.select.neverCleanUp'), icon: 'shield', disabled, onselect: () => run(true) },
		{ label: tr('mediafiles.select.allowCleanUp'), icon: 'clock', disabled, onselect: () => run(false) }
	];
}

export async function refreshTitle(t: TitleView) {
	try {
		await api.post(`/titles/${t.id}/refresh`, {});
		toasts.push(tr('library.page.refreshing', { name: t.name }), 'info');
	} catch (e) {
		toasts.push(tr('library.page.refreshFailed'), 'fail', { body: plainReason(message(e)).text });
	}
}

/** Says how a relink went; null when it could not run. */
export function relinkReport(rs: RelinkResult[] | null) {
	if (!rs) toasts.push(tr('mediafiles.bulk.relinkError'), 'info');
	else {
		const bad = rs.filter((r) => r.error);
		const ok = rs.length - bad.length;
		if (bad.length) toasts.push(tr('mediafiles.bulk.relinkDone', { n: ok.toLocaleString(appLocale()) }), 'info', { body: tr('mediafiles.bulk.relinkFailed', { names: bad.map((r) => `${r.name || '#' + r.title_id}: ${r.error}`).join('; ') }) });
		else toasts.push(tr('mediafiles.bulk.relinkDone', { n: ok.toLocaleString(appLocale()) }), 'ok');
	}
}
