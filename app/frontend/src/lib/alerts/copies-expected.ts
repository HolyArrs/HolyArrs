import { t } from '#lib/core/i18n/i18n.svelte.ts';
import { api, message } from '../core/api.ts';
import { toasts } from '../core/toasts.svelte.ts';
import { recheckSettingsStatus } from './settings-status.svelte.ts';

// The same switch as on Settings > Library folders; the folder checks run again so the warning goes at once.
export async function markCopiesExpected(folder: number): Promise<void> {
	try {
		await api.put(`/library-folders/${folder}`, { copies_expected: true });
		await recheckSettingsStatus('library_folder');
	} catch (e) {
		toasts.push(t('settings.libraryFolders.couldntSave'), 'fail', { body: message(e) });
	}
}
