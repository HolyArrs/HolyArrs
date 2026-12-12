<script lang="ts">
	// MOCK (18732): the Stage toolbar, used by the Logo stage (2b).
	import { clamp, CORNER, type LogoCtx } from './ctx.ts';
	let { c, file = false }: { c: LogoCtx; file?: boolean } = $props();
	const step = (k: 'size' | 'rot', d: number) => c.lg && c.patch(k === 'size' ? { size: clamp(c.lg.size + d, 50, 200) } : { rot: clamp(c.lg.rot + d, -45, 45) });
</script>
{#if c.lg}
	<div class="tb" role="toolbar" aria-label="Decoration">
		<button type="button" onclick={() => step('size', -10)} aria-label="Smaller">−</button><span>{c.lg.size}%</span><button type="button" onclick={() => step('size', 10)} aria-label="Bigger">+</button>
		<i></i>
		<button type="button" onclick={() => step('rot', -5)} aria-label="Turn left">⟲</button><span>{c.lg.rot}°</span><button type="button" onclick={() => step('rot', 5)} aria-label="Turn right">⟳</button>
		<i></i>
		<button type="button" class="w" aria-pressed={c.lg.x === CORNER.x && c.lg.y === CORNER.y} onclick={() => c.patch(CORNER)}>Corner</button>
		{#if file}
			<i></i>
			<button type="button" class="w" onclick={c.upload} data-testid="theme-editor-logo-upload">{c.url ? 'Replace' : 'Picture'}</button>
			{#if c.url}<button type="button" class="w" onclick={() => c.patch({ file: undefined })}>Remove</button>{/if}
		{/if}
	</div>
{/if}
<style>
	.tb { display: flex; flex-wrap: wrap; justify-content: center; align-items: center; gap: 4px; padding: 4px; border-radius: 20px; background: var(--surface-3); box-shadow: 0 4px 12px rgb(0 0 0 / .18), inset 0 0 0 1px var(--line); }
	button { min-width: 32px; height: 32px; border: 0; border-radius: var(--r-pill); background: transparent; color: var(--text); font: 600 14px/1 var(--font-ui); cursor: pointer; }
	button:hover { background: var(--surface-2); } button:active { transform: scale(0.96); }
	.w { padding: 0 12px; font-size: 13px; } .w[aria-pressed='true'] { color: var(--accent); }
	span { min-width: 40px; text-align: center; font: var(--t-footnote); font-variant-numeric: tabular-nums; color: var(--text); }
	i { width: 1px; height: 20px; background: var(--line); }
	/* Compact so the toolbar fits the narrower decoration column (Logo tab 40/60). */
	button { min-width: 28px; }
	.w { padding: 0 8px; }
	span { min-width: 34px; }
</style>
