<script lang="ts">
	// A game's state as a small coloured pill.
	import type { Tone } from './words.ts';

	let { label, tone }: { label: string; tone: Tone } = $props();
</script>

<span class="pill {tone}" data-testid="game-state">{label}</span>

<style>
	.pill {
		display: inline-flex;
		align-items: center;
		height: 22px;
		padding: 0 9px;
		border-radius: var(--r-pill);
		font: 600 12px/1 var(--font-ui);
		white-space: nowrap;
		background: color-mix(in srgb, var(--text) 9%, transparent);
		color: var(--text-muted);
	}
	.ok {
		background: color-mix(in srgb, var(--ok) 18%, transparent);
		color: var(--ok-text);
	}
	.info {
		background: color-mix(in srgb, var(--info) 18%, transparent);
		color: var(--info-text);
	}
	.wait {
		background: color-mix(in srgb, var(--wait) 18%, transparent);
		color: var(--wait-text);
	}
	.fail {
		background: color-mix(in srgb, var(--fail) 18%, transparent);
		color: var(--fail-text);
	}
</style>
