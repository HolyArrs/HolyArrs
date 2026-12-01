<!-- Points a Version at the folder its title was renamed to on disk. -->
<script lang="ts">
	import Button from '#lib/ui/Button.svelte';
	import { shortFolder } from '#lib/ui/TitleHero.svelte';
	import { api, message } from '../core/api.ts';
	import { toasts } from '../core/toasts.svelte.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import type { VersionView } from '../core/types.ts';

	let { titleId, onchange }: { titleId: number; onchange: () => void | Promise<void> } = $props();
	let dialog: HTMLDialogElement | undefined = $state();
	let version = $state<VersionView | null>(null);
	let folder = $state('');
	let error = $state('');
	let busy = $state(false);

	export function open(v: VersionView) {
		version = v;
		folder = '';
		error = '';
		dialog?.showModal();
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (!version || busy) return;
		busy = true;
		error = '';
		try {
			await api.post(`/titles/${titleId}/versions/${version.id}/relink`, { folder: folder.trim() });
			dialog?.close();
			toasts.push(t('mediafiles.copy.relinked'), 'ok');
			try { await onchange(); } catch { /* saved; the page catches up on its next reload */ }
		} catch (err) {
			error = message(err);
		} finally {
			busy = false;
		}
	}
</script>

<dialog bind:this={dialog} aria-labelledby="relink-title" class="modal">
	<form onsubmit={save}>
		<h2 id="relink-title" class="h2">{t('mediafiles.copy.relink')}</h2>
		<p class="small muted">{t('mediafiles.copy.relinkNote', { folder: shortFolder(version?.folder_path) })}</p>
		<div class="field" style="margin-top: var(--s-5)">
			<label for="relink-folder">{t('mediafiles.copy.relinkFolder')}</label>
			<input id="relink-folder" class="input" dir="ltr" bind:value={folder} maxlength="300" required />
		</div>
		{#if error}<p class="form-error" role="alert">{error}</p>{/if}
		<div class="row modal-actions">
			<Button variant="plain" onclick={() => dialog?.close()}>{t('movies.versions.cancel')}</Button>
			<Button variant="primary" type="submit" disabled={busy || !folder.trim()} {busy}>{t('mediafiles.copy.relinkGo')}</Button>
		</div>
	</form>
</dialog>
