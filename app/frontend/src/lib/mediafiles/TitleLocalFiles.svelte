<!-- One title's saved artwork and NFO files: fill the missing ones or refresh the unchanged ones HolyArrs saved. Shown only while saving is on. -->
<script lang="ts">
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { message } from '#lib/core/api.ts';
	import { session } from '#lib/core/session.svelte.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import SettingRow from '#lib/ui/SettingRow.svelte';
	import Button from '#lib/ui/Button.svelte';
	import { fillLocalFiles, LOCAL_FILES_FEATURE, readLocalFiles, refreshLocalFiles, skipKind, skipReason, skippedLocalFiles, type LocalSkip } from './local-files.ts';

	let { titleId }: { titleId: number } = $props();

	let on = $state(false);
	let skipped = $state<LocalSkip[]>([]);
	let busy = $state(false);
	const allowed = $derived(!session.held(LOCAL_FILES_FEATURE) && session.can('manage_library') && !session.s.handsOff);

	$effect(() => {
		const id = titleId;
		if (!allowed) return;
		void readLocalFiles()
			.then((c) => {
				on = c.enabled;
				if (on) return skippedLocalFiles(id).then((s) => (skipped = s));
			})
			.catch(() => (on = false));
	});

	async function run(kind: 'fill' | 'refresh') {
		busy = true;
		try {
			await (kind === 'fill' ? fillLocalFiles(titleId) : refreshLocalFiles(titleId));
			toasts.push(kind === 'fill' ? t('settings.localFiles.filling') : t('settings.localFiles.refreshing'), 'info');
		} catch (e) {
			toasts.push(t('settings.localFiles.runFailed'), 'fail', { body: message(e) });
		} finally {
			busy = false;
		}
	}
	const tip = $derived(skipped.length ? t('settings.localFiles.titleSkipped', { n: skipped.length, why: skipped.slice(0, 3).map((s) => `${skipKind(s.kind)}: ${skipReason(s.reason)}`).join(', ') }) : t('settings.localFiles.titleRowHint'));
</script>

{#if allowed && on}
	<SettingRow label={t('settings.localFiles.titleRow')} {tip} tipWrap testid="local-files-row">
		<span class="lf-btns">
			<Button size="sm" variant="secondary" disabled={busy} onclick={() => run('fill')} data-testid="local-files-title-fill">{t('settings.localFiles.fill')}</Button>
			<Button size="sm" variant="plain" disabled={busy} onclick={() => run('refresh')} data-testid="local-files-title-refresh">{t('settings.localFiles.refresh')}</Button>
		</span>
	</SettingRow>
{/if}

<style>
	.lf-btns {
		display: inline-flex;
		flex-wrap: wrap;
		gap: 6px;
	}
</style>
