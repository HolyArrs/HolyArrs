// The plugin pages this person may open, shared by the sidebar and the Add-ons page so a pin shows at once.
import { api } from '#lib/core/api.ts';
import type { PluginPageEntry } from './plugin-cards.ts';

export const pagesNow = $state<{ list: PluginPageEntry[] }>({ list: [] });
let asked = 0;

/** The app's own sidebar rows as the owner sees them, for picking a spot (set by the frame). */
export const SIDEBAR_ROWS = Symbol('sidebar rows');
export type SidebarRows = () => { id: string; label: string | null; items: { href: string; label: string }[] }[];

/** Only the newest read counts. A failed one keeps the last list, so a short outage doesn't empty the sidebar. */
export async function refreshPluginPages(): Promise<void> {
	const mine = ++asked;
	const r = await api.get<{ pages?: PluginPageEntry[] }>('/plugin-pages').catch(() => null);
	if (r && mine === asked) pagesNow.list = r.pages ?? [];
}

/** At sign-out: nothing stays, and an answer still on its way is dropped. */
export function forgetPluginPages(): void {
	asked++;
	pagesNow.list = [];
}
