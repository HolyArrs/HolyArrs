import { t } from '#lib/core/i18n/i18n.svelte.ts';
import type { Perm } from '../core/session.svelte.ts';

/** Each permission as the People page names it. */
export function permWords(): Record<Perm, string> {
	return {
		ask: t('settings.users.permAsk'),
		ask_movies: t('settings.users.permAskMovies'),
		ask_shows: t('settings.users.permAskShows'),
		ask_four_k: t('settings.users.permAsk4k'),
		auto_approve: t('settings.users.permAutoMovies'),
		auto_approve_shows: t('settings.users.permAutoShows'),
		auto_approve_four_k: t('settings.users.permAuto4k'),
		approve: t('settings.users.permApprove'),
		manage_library: t('settings.users.permLibrary'),
		settings: t('settings.users.permSettings'),
		save_files: t('settings.users.permSaveFiles')
	};
}
