// The folder cards and a folder's settings share these: the kind's word and icon, and the free room split for display.
import { t } from '#lib/core/i18n/i18n.svelte.ts';
import { bytes } from '#lib/core/format.ts';

export const kindWord = (k: string) => (k === 'show' ? t('settings.libraryFolders.shows') : k === 'music' ? t('settings.libraryFolders.music') : t('settings.libraryFolders.movies'));
export const kindIcon = (k: string) => (k === 'show' ? 'tv' : k === 'music' ? 'music' : 'film') as 'tv' | 'music' | 'film';
// The number and its unit apart, so the number can stand out as on the Home storage tile.
export const sizeParts = (n: number) => {
	const [num, unit = ''] = bytes(n).split(' ');
	return { num, unit };
};
// The size sits inside the translated line, so each language keeps its own word order ("16 TB free", "свободно 16 ТБ").
export const freeParts = (n: number) => t('settings.libraryFolders.free', { unit: '' }).split('');
