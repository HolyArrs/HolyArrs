<script lang="ts">
	// Opens a trailer on YouTube, for when it will not play here: a plain link under a card, or a glass pill over the player.
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import Icon from './Icon.svelte';
	import { session } from '../core/session.svelte.ts';
	import { watchUrl } from '../core/trailer/trailer.ts';

	let {
		videoKey,
		name,
		glass = false,
		onclick
	}: {
		videoKey: string | undefined;
		/** What it opens, as a screen reader says it. */
		name: string;
		glass?: boolean;
		onclick?: () => void;
	} = $props();

	// The players here never lead a Kid account out to YouTube, so this does not either.
	const href = $derived(session.kid ? '' : watchUrl(videoKey));
</script>

{#if href}
	<a class="yt" class:glass {href} target="_blank" rel="noopener noreferrer" aria-label={t('ui.youTubeLink.open', { name })} data-testid="youtube-link" {onclick}>{t('ui.youTubeLink.site')}<Icon name="arrowUpRight" size={14} /></a>
{/if}

<style>
	.yt { display: inline-flex; align-items: center; gap: 4px; flex: none; min-height: 24px; color: var(--text-muted); font: 600 13px/1 var(--font-ui); white-space: nowrap; border-radius: var(--r-sm); }
	.yt:hover { color: var(--text); text-decoration: underline; text-underline-offset: 3px; }
	.yt:focus-visible { outline: none; box-shadow: var(--focus-ring); }
	.glass { min-height: 44px; padding: 0 14px 0 18px; border-radius: var(--r-btn); background: var(--on-art-fill); color: var(--on-art); font-size: 15px; -webkit-backdrop-filter: blur(16px) saturate(160%); backdrop-filter: blur(16px) saturate(160%); box-shadow: inset 0 0 0 1px var(--on-art-ring); }
	.glass:hover { background: var(--on-art-fill-hover); color: var(--on-art); text-decoration: none; }
	/* A finger needs the full touch size. */
	@media (max-width: 767px), (pointer: coarse) { .yt { min-height: 44px; } }
</style>
