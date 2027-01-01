// Saved artwork and NFO files beside Library media (held back behind local_artwork_nfo).
import { api } from '#lib/core/api.ts';
import { appLocale, t } from '#lib/core/i18n/i18n.svelte.ts';

export const LOCAL_FILES_FEATURE = 'local_artwork_nfo';

export type ArtKind = 'poster' | 'fanart' | 'banner' | 'clearlogo' | 'season_poster' | 'episode_thumb';

export interface LocalFolderChoice {
	nfo: boolean;
	artwork: ArtKind[];
}

export interface LocalFiles {
	enabled: boolean;
	nfo: boolean;
	artwork: ArtKind[];
	language: string;
	fallback_language: string;
	folders: Record<string, LocalFolderChoice>;
	artwork_kinds: ArtKind[];
	languages: string[];
}

// One save names only the choices it changes, so another tab's or an older page's other choices stay as they are.
// A folder takes only the fields sent ({} starts its own choice from the general one); null puts it back on the general choice.
export type LocalFilesChange = Partial<Pick<LocalFiles, 'enabled' | 'nfo' | 'artwork' | 'language' | 'fallback_language'>> & { folders?: Record<string, Partial<LocalFolderChoice> | null> };

export interface LocalSkip {
	title_id: number;
	title_name: string;
	kind: string;
	name: string;
	reason: string;
	tries: number;
	updated_at: string;
	/** HolyArrs saved the file and only its refresh failed: Refresh tries it again. */
	refresh: boolean;
}

export const readLocalFiles = () => api.get<LocalFiles>('/settings/local-files');
export const saveLocalFiles = (change: LocalFilesChange) => api.put<LocalFiles>('/settings/local-files', change);
export const fillLocalFiles = (titleId?: number) => api.post<{ job_id: number }>('/local-files/fill', titleId ? { title_id: titleId } : undefined);
export const refreshLocalFiles = (titleId?: number) => api.post<{ job_id: number }>('/local-files/refresh', titleId ? { title_id: titleId } : undefined);
export const skippedLocalFiles = (titleId?: number) => api.get<LocalSkip[]>(titleId ? `/local-files/skipped?title_id=${titleId}` : '/local-files/skipped');

/** The artwork kind's name on screen. */
export function artLabel(kind: string): string {
	return t(`settings.localFiles.art.${kind}`);
}

/** Why a file could not be saved, in words. */
export function skipReason(code: string): string {
	const known = ['no_tmdb_id', 'details_unavailable', 'no_picture', 'picture_failed', 'no_banner_source', 'write_failed', 'episode_unknown'];
	return known.includes(code) ? t(`settings.localFiles.reason.${code}`) : code;
}

/** A skipped file's kind on screen: a season poster names its season. */
export function skipKind(kind: string): string {
	if (kind === 'nfo') return t('settings.localFiles.nfoShort');
	if (kind === 'thumb') return artLabel('episode_thumb');
	const [art, season] = kind.split(':');
	return season ? `${artLabel(art)} ${season === '0' ? t('settings.localFiles.specials') : season}` : artLabel(art);
}

/** A language code (de, pt-br) by its name in the app's language. */
export function languageName(code: string): string {
	try {
		return new Intl.DisplayNames([appLocale() ?? 'en'], { type: 'language' }).of(code) ?? code;
	} catch {
		return code;
	}
}

/** Toggles one artwork kind in a list, kept in the given order. */
export function toggleArt(list: ArtKind[], kind: ArtKind, on: boolean, order: ArtKind[]): ArtKind[] {
	const set = new Set(list);
	if (on) set.add(kind);
	else set.delete(kind);
	return order.filter((k) => set.has(k));
}
