// The plugin pages this person may open, shared by the sidebar and the Plugins page so a pin shows at once.
import { api } from '#lib/core/api.ts';
import type { PluginPageEntry } from './plugin-cards.ts';

export const pagesNow = $state<{ list: PluginPageEntry[] }>({ list: [] });

/** A failed read keeps the last list, so a short outage doesn't empty the sidebar. */
export async function refreshPluginPages(): Promise<void> {
	const r = await api.get<{ pages?: PluginPageEntry[] }>('/plugin-pages').catch(() => null);
	if (r) pagesNow.list = r.pages ?? [];
}
