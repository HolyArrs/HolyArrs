<script lang="ts">
	// "Search names" of one season: other names releases give it.
	import Button from '#lib/ui/Button.svelte';
	import { api, message } from '#lib/core/api.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';

	let { titleId, season, names, onsaved }: { titleId: number; season: number; names: string[]; onsaved?: () => Promise<void> | void } = $props();

	let editing = $state(false);
	let busy = $state(false);
	let values = $state(['', '', '']);

	function start() {
		values = [0, 1, 2].map((i) => names[i] ?? '');
		editing = true;
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		try {
			await api.put(`/titles/${titleId}/seasons/${season}`, { other_names: values.map((v) => v.trim()).filter(Boolean) });
			await onsaved?.();
			editing = false;
		} catch (err) {
			toasts.push(t('discover.titleLibrary.couldntSave'), 'fail', { body: message(err) });
		} finally {
			busy = false;
		}
	}
</script>

<div class="sn" data-testid="season-names">
	<div class="sn-head">
		<span class="sn-text"><b>{t('mediafiles.searchWords.label')}</b>{#if names.length && !editing}<small dir="auto">{names.join(' · ')}</small>{/if}</span>
		{#if !editing}<Button size="sm" onclick={start}>{t('mediafiles.ownTitle.change')}</Button>{/if}
	</div>
	{#if editing}
		<form onsubmit={save}>
			{#each values, i (i)}
				<input class="input" bind:value={values[i]} minlength="3" maxlength="120" autocomplete="off" dir="auto" aria-label="{t('mediafiles.searchWords.label')} {i + 1}" />
			{/each}
			<span class="hint">{t('shows.tools.namesHint')}</span>
			<div class="sn-actions">
				<Button variant="plain" onclick={() => (editing = false)}>{t('mediafiles.dialogs.cancel')}</Button>
				<Button variant="primary" type="submit" disabled={busy} {busy}>{t('mediafiles.dialogs.save')}</Button>
			</div>
		</form>
	{/if}
</div>

<style>
	.sn { display: grid; gap: 12px; padding: 12px 14px; border-radius: var(--r-card); background: var(--surface-2); }
	.sn-head { display: flex; align-items: center; justify-content: space-between; gap: 14px; }
	.sn-text { display: grid; gap: 3px; min-width: 0; }
	.sn-text b { font: 600 13.5px/1.35 var(--font-ui); }
	.sn-text small { color: var(--text-muted); font: 500 12.5px/1.35 var(--font-ui); overflow-wrap: anywhere; }
	form { display: flex; flex-direction: column; gap: 8px; }
	.sn-actions { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 8px; margin-top: 4px; }
</style>
