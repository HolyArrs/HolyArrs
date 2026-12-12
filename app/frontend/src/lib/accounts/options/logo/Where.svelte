<script lang="ts">
	import type { LogoCtx } from './ctx.ts';
	let { c }: { c: LogoCtx } = $props();
	const W = [['sidebar', 'Sidebar'], ['loading', 'Loading'], ['tab', 'Tab icon']] as const;
</script>
{#if c.lg}
	<div class="w" role="group" aria-label="Where it shows"><span class="sl">Shows on</span>{#each W as [k, l] (k)}<button type="button" class="chip" aria-pressed={c.lg[k]} onclick={() => c.patch({ [k]: !c.lg?.[k] })}>{l}</button>{/each}</div>
{/if}
<style>
	.w { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
	.sl { font: var(--t-footnote); color: var(--text-muted); }
	.chip { height: 32px; padding: 0 12px; border: 0; border-radius: var(--r-pill); background: transparent; box-shadow: inset 0 0 0 1px var(--line-strong); color: var(--text-muted); font: 600 13px/1 var(--font-ui); cursor: pointer; }
	.chip[aria-pressed='true'] { background: var(--surface-3); color: var(--text); }
</style>
