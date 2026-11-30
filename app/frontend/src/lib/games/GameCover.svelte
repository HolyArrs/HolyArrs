<script lang="ts">
	// A game's cover from IGDB or RAWG, or its initials on a tinted card when it has none or it fails to load.
	import { initials } from './words.ts';

	let { src, name, wide = false }: { src: string; name: string; wide?: boolean } = $props();
	let failed = $state(false);
	$effect(() => {
		void src;
		failed = false;
	});
</script>

<div class="cover" class:wide>
	{#if src && !failed}
		<img {src} alt="" loading="lazy" decoding="async" referrerpolicy="no-referrer" onerror={() => (failed = true)} />
	{:else}
		<span class="ph" aria-hidden="true">{initials(name)}</span>
	{/if}
</div>

<style>
	.cover {
		position: relative;
		aspect-ratio: 3 / 4;
		width: 100%;
		border-radius: var(--r-card);
		overflow: hidden;
		background: color-mix(in srgb, var(--accent) 14%, var(--surface-2, var(--bg)));
		border: 1px solid var(--line);
	}
	.cover.wide {
		aspect-ratio: 16 / 9;
	}
	img {
		width: 100%;
		height: 100%;
		object-fit: cover;
		display: block;
	}
	.ph {
		position: absolute;
		inset: 0;
		display: grid;
		place-items: center;
		font: 700 28px/1 var(--font-display, var(--font-ui));
		color: var(--accent-text);
		letter-spacing: 0.04em;
	}
</style>
