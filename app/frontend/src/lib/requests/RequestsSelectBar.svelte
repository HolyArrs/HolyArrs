<script lang="ts">
	// The bar of the ticked requests, in the place and look of the Library's select bar.
	import Button from '#lib/ui/Button.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import { dropIn, dropOut } from '../core/transitions.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';

	let { n, total, onall, onapprove, ondecline, onstop }: {
		/** Ticked requests, and how many could be. */
		n: number;
		total: number;
		onall: () => void;
		onapprove: () => void;
		ondecline: () => void;
		onstop: () => void;
	} = $props();
</script>

<div class="select-bar" data-unsaved role="toolbar" aria-label={t('requests.board.selected')} data-testid="requests-select-bar" in:dropIn out:dropOut>
	<IconButton icon="x" label={t('mediafiles.select.stop')} onclick={onstop} />
	<span class="count" aria-live="polite">{t('mediafiles.select.count', { n })}</span>
	<!-- With all ticked, Select none does what the close button does. -->
	<Button variant="plain" onclick={n === total ? onstop : onall}>{n === total ? t('mediafiles.select.none') : t('mediafiles.select.all', { n: total })}</Button>
	<span class="answers">
		<Button icon="x" onclick={ondecline} data-testid="select-decline">{t('requests.page.declineN', { n })}</Button>
		<Button variant="primary" class="yes" icon="check" onclick={onapprove} data-testid="select-approve">{t('requests.page.approveN', { n })}</Button>
	</span>
</div>

<style>
	.select-bar { --sheet-a: var(--theme-sheet-a, light-dark(#ffffff, #212126)); position: sticky; bottom: 16px; z-index: 20; display: flex; flex-wrap: wrap; align-items: center; gap: 6px; padding: 10px 12px; border-radius: var(--r-panel); background: color-mix(in srgb, var(--sheet-a) 90%, transparent); -webkit-backdrop-filter: blur(16px); backdrop-filter: blur(16px); box-shadow: var(--shadow-card), inset 0 1px 0 rgb(255 255 255 / 6%), 0 8px 28px color-mix(in srgb, var(--shade, #000) 25%, transparent); }
	.count { padding: 0 8px; font: var(--t-subhead); font-weight: 600; font-variant-numeric: tabular-nums; }
	/* Approve is green, as on the cards. */
	.answers > :global(.ui-btn.yes) { background: var(--ok-fill); color: #fff; }
	.answers > :global(.ui-btn.yes:hover) { background: var(--ok-fill-hover); }
	.answers { display: flex; flex-wrap: wrap; gap: 6px; margin-inline-start: auto; }
	/* Phones: the bar stays above the bottom tab bar and the safe area, with the two answers on a row of their own. */
	@media (max-width: 767px) { .select-bar { bottom: calc(var(--tabbar, 56px) + env(safe-area-inset-bottom, 0px) + 8px); } }
	@media (max-width: 639px) { .answers { flex: 1 1 100%; } .answers > :global(.ui-btn) { flex: 1 1 auto; } }
</style>
