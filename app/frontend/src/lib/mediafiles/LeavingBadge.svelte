<!-- On a title page: when a clean-up rule picked the title, the day it leaves. HolyArrsDev: the Keep switch (which no rule
ever passes) moved from a tick box here to the hero's broom button (CleanupKeepButton); both read cleanup-keep.svelte.ts. -->
<script lang="ts">
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { date } from '#lib/core/format.ts';
	import { session } from '#lib/core/session.svelte.ts';
	import Icon from '#lib/ui/Icon.svelte';
	import { cleanupKeep, loadCleanupKeep } from './cleanup-keep.svelte.ts';

	let { titleId }: { titleId: number } = $props();

	const canKeep = $derived(session.can('users'));
	$effect(() => loadCleanupKeep(titleId));
	const info = $derived(cleanupKeep.id === titleId ? cleanupKeep.info : null);
</script>

{#if info?.leaves_at}
	<div class="leaving" data-testid="title-leaving">
		<span class="badge"><Icon name="clock" size={16} /> {t('mediafiles.cleanup.leavesOn', { date: date(info.leaves_at) })}</span>
		{#if !canKeep}<span class="muted xs">{t('mediafiles.cleanup.watchBefore')}</span>{/if}
	</div>
{/if}

<style>
	.leaving { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 16px; margin: 8px 0; min-width: 0; }
	.badge { display: inline-flex; align-items: center; gap: 6px; padding: 4px 10px; border-radius: 999px; background: color-mix(in srgb, var(--accent) 14%, transparent); color: var(--accent-text); font: 600 13px/1.2 var(--font-ui); }
</style>
