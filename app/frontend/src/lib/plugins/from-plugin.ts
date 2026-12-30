// Adding a plugin as a download client, a search source or a media server: which plugins can, and what is sent.
import type { Plugin } from './types.ts';

export type FromPluginKind = 'downloader' | 'source' | 'mediaserver';

const scopeOf: Record<FromPluginKind, string> = { downloader: 'sources.downloader', source: 'sources.releases', mediaserver: 'media-servers.provider' };

/** The official plugin that can serve a Downloader kind HolyArrs has built in, by kind. */
export const builtInKindPlugins: Partial<Record<string, string>> = { transmission: 'transmission' };

/** An installed plugin whose approved access includes the hook for kind. */
export function servesAs(p: Pick<Plugin, 'installed' | 'access'>, kind: FromPluginKind): boolean {
	return !!p.installed && !!p.access?.actions?.includes(scopeOf[kind]);
}

/** Whether p can be added on its own. One that serves a built-in Downloader kind can't: it needs a saved Downloader to talk to. */
export function addsAs(p: Pick<Plugin, 'id' | 'installed' | 'access'>, kind: FromPluginKind): boolean {
	return servesAs(p, kind) && !(kind === 'downloader' && Object.values(builtInKindPlugins).includes(p.id));
}

/** The body that adds p: its own address plugin://<id>, and the first download type it brings, if any. */
export function fromPluginBody(p: Pick<Plugin, 'id' | 'name' | 'download_types'>, kind: FromPluginKind): Record<string, unknown> {
	const url = `plugin://${p.id}`;
	const own = p.download_types?.[0];
	if (kind === 'mediaserver') return { name: p.name, kind: 'plugin', url };
	if (kind === 'source') return own ? { name: p.name, format: 'torznab', protocol: own, url } : { name: p.name, format: 'torznab', url };
	return own ? { name: p.name, kind: 'plugin', protocol: own, url } : { name: p.name, kind: 'plugin-torrent', url };
}
