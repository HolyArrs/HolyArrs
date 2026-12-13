// Check files against disk: the report's shape and the calls the sheet makes.
import { api } from '../core/api.ts';

export type DiskEntry = { file_id: number; title: string; path: string };
export type DiskTitle = { id: number; name: string; files: number };
export type DiskReport = {
	folder_id: number;
	reason?: string;
	empty: boolean;
	checked: number;
	unread: number;
	gone: DiskEntry[];
	back: DiskEntry[];
	titles: DiskTitle[];
	gone_total: number;
	back_total: number;
	titles_total: number;
	no_files: number;
};
export type DiskFixed = { missing: number; present: number; skipped: number };

export const checkDisk = (folderId: number) => api.get<DiskReport>(`/library-folders/${folderId}/disk-check`);

export const fixDisk = (folderId: number, fix: { missing?: number[]; present?: number[]; folder_empty?: boolean }) =>
	api.post<DiskFixed>(`/library-folders/${folderId}/disk-check`, { missing: [], present: [], ...fix });

// Removes titles from the Library only: no file is touched and none joins the Never-add list.
export const removeTitles = (ids: number[]) =>
	api.post<{ applied: number; protected: string[]; failed: { name?: string }[] }>('/titles/delete', { ids, delete_files: false, never_add: false, apply: true });

export const matches = (r: DiskReport) => !r.reason && !r.gone_total && !r.back_total && !r.titles_total;
