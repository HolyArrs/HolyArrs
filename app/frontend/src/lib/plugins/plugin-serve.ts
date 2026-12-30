// A Downloader kind HolyArrs has built in can be served by its official plugin instead: what the card says, and the switch each way.
import { api } from '#lib/core/api.ts';
import { t } from '#lib/core/i18n/i18n.svelte.ts';
import { formBody, formFrom, kindWords, type DownloaderView } from '#lib/downloads/index.ts';
import { builtInKindPlugins } from './from-plugin.ts';
import type { Plugin } from './types.ts';
import { pluginState } from './view.ts';

/** The plugin for this Downloader: the one it names, else the official one for its kind. */
export function pluginIdFor(d: Pick<DownloaderView, 'kind' | 'plugin'>): string {
	return d.plugin || builtInKindPlugins[d.kind] || '';
}

/** The host and port a plugin must be let to, or null for an address plugins never get: an IP address or this computer. */
export function pluginHost(url: string): string | null {
	let u: URL;
	try {
		u = new URL(url);
	} catch {
		return null;
	}
	const name = u.hostname.toLowerCase().replace(/\.$/, '');
	// The browser writes every IPv4 form, 127.1 included, as four numbers.
	if (!name || name.startsWith('[') || /^[\d.]+$/.test(name) || name === 'localhost' || name.endsWith('.localhost')) return null;
	return `${name}:${u.port || (u.protocol === 'https:' ? 443 : 80)}`;
}

/** Whether the owner already lets p reach host. Any entry for a name also opens its ports 80 and 443. */
export function reachesHost(p: Pick<Plugin, 'owner_hosts'>, host: string): boolean {
	const [name, port] = host.split(':');
	return (p.owner_hosts ?? []).some((h) => h === host || ((port === '80' || port === '443') && h.split(':')[0] === name));
}

/** What the card says while a plugin serves d. Without the plugins (only the owner reads them) it just names it. */
export function servedLine(d: DownloaderView, plugins: Plugin[] | null): { text: string; bad: boolean; host?: string } {
	const p = plugins?.find((x) => x.id === d.plugin);
	const plugin = p?.name ?? kindWords[d.kind];
	if (!p) return { text: t('settings.downloaders.servedBy', { plugin }), bad: false };
	if (pluginState(p) !== 'running') return { text: t('settings.downloaders.servedStopped', { plugin }), bad: true };
	const host = pluginHost(d.url);
	if (host && !reachesHost(p, host)) return { text: t('settings.downloaders.servedNoHost', { plugin, host }), bad: true, host };
	return { text: t('settings.downloaders.servedBy', { plugin }), bad: false };
}

/** Adds host to what the owner lets p reach. Saving the hosts restarts the plugin, so nothing is sent when it is there. */
export async function letReach(p: Plugin, host: string): Promise<boolean> {
	if (reachesHost(p, host)) return false;
	await api.put(`/plugins/${encodeURIComponent(p.id)}/owner-hosts`, { hosts: [...(p.owner_hosts ?? []), host] });
	return true;
}

type Tested = { ok: boolean; text: string; cause?: string };
const BACK_WITHIN = 5000;

/**
 * Tests d through a plugin that was just restarted. Until it asks for work
 * again the server only says it did not answer, with no cause, so that answer
 * is asked again for a few seconds; a refused password is final at once.
 */
export async function testOnceBack(d: DownloaderView, typed?: Record<string, unknown>): Promise<Tested> {
	const until = Date.now() + BACK_WITHIN;
	for (;;) {
		const r = await api.post<Tested>(`/downloaders/${d.id}/test`, typed);
		if (r.ok || r.cause || Date.now() >= until) return r;
		await new Promise((done) => setTimeout(done, 300));
	}
}

// The whole form goes along: a save that leaves the categories out lets HolyArrs pick them again.
const body = (d: DownloaderView, plugin: string, secret = '') => ({ ...formBody(formFrom(d)), secret, plugin });

/**
 * Moves d to plugin p. It is tested through the plugin before it is saved: a
 * password typed wrong would otherwise replace the one that works. When it
 * fails, the plugin loses the host it was just let to.
 */
export async function usePlugin(d: DownloaderView, p: Plugin, host: string, secret: string): Promise<DownloaderView> {
	const added = await letReach(p, host);
	try {
		const typed = body(d, p.id, secret);
		const r = added ? await testOnceBack(d, typed) : await api.post<Tested>(`/downloaders/${d.id}/test`, typed);
		if (!r.ok) throw new Error(r.text);
		return await api.put<DownloaderView>(`/downloaders/${d.id}`, typed);
	} catch (err) {
		if (added) await api.put(`/plugins/${encodeURIComponent(p.id)}/owner-hosts`, { hosts: p.owner_hosts ?? [] }).catch(() => {});
		throw err;
	}
}

/** Gives d back to the built-in code; its saved password stays. */
export function useBuiltIn(d: DownloaderView): Promise<DownloaderView> {
	return api.put<DownloaderView>(`/downloaders/${d.id}`, body(d, ''));
}
