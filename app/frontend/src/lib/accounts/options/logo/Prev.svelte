<script lang="ts">
	import BrandMark from '#lib/ui/BrandMark.svelte';
	import type { LogoCtx } from './ctx.ts';
	let { c, px = 96, mark = 52 }: { c: LogoCtx; px?: number; mark?: number } = $props();
	const live = $derived(!!(c.own && c.lg?.file));
</script>
<div class="pv" class:drag={live} data-theme={c.mode} style="{c.vars};width:{px}px;height:{px}px" onpointerdown={c.drag} onkeydown={c.key} tabindex={live ? 0 : -1} role="application" aria-label="Decoration position. Drag, or use the arrow keys." data-testid="theme-editor-logo-thumb"><BrandMark size={mark} logo={c.mark} at="always" /></div>
<style>
	.pv { display: grid; place-items: center; flex: none; border-radius: var(--r-card); background: var(--bg); box-shadow: 0 0 0 1px var(--line); }
	.pv.drag { cursor: grab; touch-action: none; }
	.pv:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
</style>
