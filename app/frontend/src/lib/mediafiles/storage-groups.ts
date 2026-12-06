// Storage groups: Library folders put together so a new title with no folder of its own lands in the first group, by priority, with room.

import { t } from '#lib/core/i18n/i18n.svelte.ts';

export type Strategy = 'most_free' | 'most_free_percent' | 'round_robin' | 'manual';
export const strategies: Strategy[] = ['most_free', 'most_free_percent', 'round_robin', 'manual'];

/** One saved group, from GET /storage-groups. */
export interface StorageGroup {
	id: number;
	name: string;
	priority: number;
	strategy: Strategy;
	min_free_space: number;
	enabled: boolean;
	library_folder_ids: number[];
}

/** Where a new title of one kind would go now, from GET /storage-groups/place. */
export interface PlaceView {
	grouped: boolean;
	library_folder?: { id: number; path: string; label: string };
	group?: string;
	choices: { id: number; path: string; label: string; free_space: number }[];
	passed: string[];
	error?: string;
}

/** GET /storage-groups: whether storage groups are turned on, and the groups, the first tried first. */
export interface StorageGroupList {
	on: boolean;
	storage_groups: StorageGroup[];
}

/** The form's fields; the free space to keep is typed in GB. The order is set on the list, not in the form. */
export interface GroupDraft {
	name: string;
	strategy: Strategy;
	minFreeGB: number;
	enabled: boolean;
	folders: number[];
}

const GB = 1024 ** 3;

export const emptyGroup = (): GroupDraft => ({ name: '', strategy: 'most_free', minFreeGB: 0, enabled: true, folders: [] });

export const draftOfGroup = (g: StorageGroup): GroupDraft => ({
	name: g.name,
	strategy: g.strategy,
	minFreeGB: Math.round((g.min_free_space / GB) * 10) / 10,
	enabled: g.enabled,
	folders: [...g.library_folder_ids]
});

/** The body POST and PUT /storage-groups/{id} take. A new group is tried after the others; its place is changed on the list. */
export const groupBody = (d: GroupDraft) => ({
	name: d.name.trim(),
	strategy: d.strategy,
	min_free_space: Math.max(0, Math.round((Number(d.minFreeGB) || 0) * GB)),
	enabled: d.enabled,
	library_folder_ids: d.folders
});

/** The group, other than the one being edited, a folder already sits in. */
export function otherGroupOf(groups: StorageGroup[], folderID: number, editing: number | null): StorageGroup | undefined {
	return groups.find((g) => g.id !== editing && g.library_folder_ids.includes(folderID));
}

/** Moves the id one place up (-1) or down (+1) in an order: a group's folders (the round robin's turns and the tie order) or the groups themselves (the order they are tried in). */
export function moveId(ids: number[], id: number, by: -1 | 1): number[] {
	const i = ids.indexOf(id);
	const j = i + by;
	if (i < 0 || j < 0 || j >= ids.length) return ids;
	const out = [...ids];
	[out[i], out[j]] = [out[j], out[i]];
	return out;
}

export const strategyWord = (s: Strategy) => t(`mediafiles.storage.strategy.${s}`);

/** What the strategy does, shown under the choice. */
export const strategyHint = (s: Strategy) => t(`mediafiles.storage.strategyHint.${s}`);
