<script lang="ts">
	import type { Snippet } from 'svelte';
	import { settingsNow } from '#lib/alerts/index.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { serverWords } from '#lib/core/i18n/server-words.ts';

	let { children }: { children: Snippet } = $props();
	const warnings = $derived(settingsNow.answer?.items.filter((item) => item.href === '/settings/sources' && item.severity !== 'info') ?? []);
</script>

{#if warnings.length}
	<div class="notice warn" role="status" data-testid="source-warnings">
		<strong>{t('core.settings.sources.label')}</strong>
		{#each warnings as warning}
			<div>{serverWords(warning.text)}</div>
		{/each}
	</div>
{/if}

{@render children()}
