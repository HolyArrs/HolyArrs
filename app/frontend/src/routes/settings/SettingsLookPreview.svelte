<script lang="ts">
	// PREVIEW ONLY (remove before PR, with settings-looks.css): a dev switch between the current Settings look and trial looks 2, 10, Frames and Compact (Frames with smaller sizes). Not translated on purpose. ?look=2 / ?look=10 / ?look=frames / ?look=compact in the address picks one; the choice is kept in this browser.
	import { onMount } from 'svelte';

	const KEY = 'holyarrs.preview.settingsLook';
	const looks = ['', '2', '10', 'frames', 'compact'] as const;
	const names: Record<string, string> = { '': 'Current', frames: 'Frames', compact: 'Compact' };
	let { look = $bindable('') }: { look?: string } = $props();

	onMount(() => {
		const asked = new URLSearchParams(location.search).get('look');
		let saved: string | null = null;
		try {
			saved = localStorage.getItem(KEY);
		} catch {
			// Storage blocked: the current look.
		}
		const pick = asked === 'current' ? '' : (asked ?? saved ?? '');
		look = (looks as readonly string[]).includes(pick) ? pick : '';
		if (asked !== null) keep(look);
	});
	function keep(v: string) {
		try {
			if (v) localStorage.setItem(KEY, v);
			else localStorage.removeItem(KEY);
		} catch {
			// Remembering is optional.
		}
	}
	function choose(v: string) {
		look = v;
		keep(v);
	}
</script>

<div class="lk" role="group" aria-label="Look (preview)" data-testid="settings-look-preview">
	<span class="lk-name">Look</span>
	{#each looks as v (v)}
		<button type="button" aria-pressed={look === v} onclick={() => choose(v)}>{names[v] ?? v}</button>
	{/each}
</div>

<style>
	.lk { display: inline-flex; align-items: center; gap: 2px; max-width: 100%; margin: 0 0 12px; padding: 2px; border-radius: 999px; background: var(--surface-2); font: 500 12px/1 var(--font-ui); }
	.lk-name { padding: 0 8px; color: var(--text-muted); }
	button { min-height: 28px; padding: 0 12px; border: 0; border-radius: 999px; background: none; color: var(--text-muted); font: inherit; cursor: pointer; }
	button[aria-pressed='true'] { background: var(--seg-thumb); color: var(--text); box-shadow: 0 0 0 1px var(--line-strong); }
	button:focus-visible { outline: none; box-shadow: var(--focus-ring); }
	@media (pointer: coarse) { button { min-height: 40px; } }
</style>
