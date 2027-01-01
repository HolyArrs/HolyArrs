<!-- Titles the chosen people finished watching, biggest first. It only suggests: each one is removed through the usual delete sheet, which the owner confirms. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { api, message } from '#lib/core/api.ts';
	import { bytes, ago } from '#lib/core/format.ts';
	import { to } from '#lib/core/paths.ts';
	import Button from '#lib/ui/Button.svelte';
	import DeleteSheet from './DeleteSheet.svelte';
	import { cleanupQuery, watchedLine, type WatchedCleanup, type WatchedTitle } from './watched-cleanup.ts';

	let list = $state<WatchedCleanup | null>(null);
	let days = $state(30);
	let picked = $state<string[]>([]);
	let error = $state('');
	let removing = $state<WatchedTitle | null>(null);
	let sheetOpen = $state(false);
	const line = $derived(watchedLine(list));

	onMount(() => void read('?days=30'));

	async function read(q: string) {
		try {
			list = await api.get<WatchedCleanup>('/library/watched-cleanup' + q);
			days = list.days;
			picked = list.people.filter((p) => p.chosen).map((p) => p.key);
			error = '';
		} catch (e) {
			error = message(e);
		}
	}

	function refresh() {
		const q = cleanupQuery(Math.max(0, Math.round(days || 0)), picked, list?.people ?? []);
		if (q) void read(q);
		else if (list) list = { ...list, found: [] };
	}

	function toggle(key: string, on: boolean) {
		picked = on ? [...picked, key] : picked.filter((k) => k !== key);
		refresh();
	}

	function removed() {
		if (list && removing) list.found = list.found.filter((f) => f.id !== removing?.id);
		removing = null;
	}
</script>

{#if list?.enabled && list.people.length}
	<section class="tp-sheet tp-pad cleanup" data-testid="watched-cleanup">
		<h2 class="fh">{t('library.stats.cleanup')}</h2>
		<p class="hint">{t('library.stats.cleanupDesc')}</p>
		<label class="days"><span class="label">{t('library.stats.cleanupDays')}</span> <input class="input" type="number" min="0" max="3650" inputmode="numeric" bind:value={days} onchange={refresh} data-testid="cleanup-days" /></label>
		<fieldset>
			<legend class="label">{t('library.stats.cleanupWho')}</legend>
			{#each list.people as p (p.key)}
				<label class="who"><input type="checkbox" checked={picked.includes(p.key)} onchange={(e) => toggle(p.key, e.currentTarget.checked)} /> {p.name} <span class="server">{p.server}</span></label>
			{/each}
		</fieldset>
		{#if error}<p class="form-error" role="alert">{error}</p>{/if}
		{#if !picked.length}<p class="hint">{t('library.stats.cleanupNobody')}</p>{:else if line}<p class="hint" aria-live="polite" data-testid="cleanup-line">{line}</p>{/if}
		{#if picked.length && list.found.length}
			<ul class="found">
				{#each list.found as x (x.id)}
					<li data-testid="cleanup-found">
						<span class="what"><a class="name" href={to(`/library/${x.id}`)}>{x.name}</a>{#if x.year}<span class="muted">{` (${x.year})`}</span>{/if}<span class="tp-sub">{t('library.stats.cleanupLast', { ago: ago(x.last_watched_at), size: bytes(x.bytes) })}</span></span>
						<Button variant="destructive" size="sm" type="button" onclick={() => { removing = x; sheetOpen = true; }}>{t('library.stats.cleanupRemove')}</Button>
					</li>
				{/each}
			</ul>
		{/if}
	</section>
{/if}
{#if removing}
	<DeleteSheet bind:open={sheetOpen} titleId={removing.id} name={removing.name} kind={removing.kind} ondone={removed} />
{/if}

<style>
	.cleanup { display: grid; gap: var(--s-3); min-width: 0; }
	.fh { font: var(--t-headline); }
	.hint { max-width: 70ch; font: var(--t-callout); }
	.form-error { margin: 0; }
	.days { display: flex; flex-wrap: wrap; align-items: center; gap: var(--s-2) var(--s-3); }
	.days .input { width: 5.5em; text-align: end; font-variant-numeric: tabular-nums; }
	fieldset { border: 0; margin: 0; padding: 0; display: flex; flex-wrap: wrap; gap: 6px; min-width: 0; }
	legend { padding: 0; margin-bottom: var(--s-2); }
	/* The same pills as the people in a clean-up rule. */
	.who { display: inline-flex; align-items: center; gap: 6px; min-height: 32px; padding: 0 12px 0 10px; border: 1px solid var(--line); border-radius: 999px; background: var(--surface-1); font: 500 13px/1.2 var(--font-ui); overflow-wrap: anywhere; cursor: pointer; transition: border-color var(--dur-fast), background var(--dur-fast); }
	.who:hover { border-color: var(--line-strong); }
	.who:has(input:checked) { border-color: color-mix(in srgb, var(--accent) 55%, var(--line)); background: color-mix(in srgb, var(--accent) 12%, var(--surface-1)); }
	.who:has(input:focus-visible) { box-shadow: var(--focus-ring); }
	.server { color: var(--text-muted); font-size: 12px; }
	.found li { display: flex; align-items: center; justify-content: space-between; gap: var(--s-3); padding: 14px 0; border-top: 1px solid var(--line); min-width: 0; }
	.found li:last-child { padding-bottom: 0; }
	.what { min-width: 0; font: var(--t-callout); overflow-wrap: anywhere; }
	.name { font-weight: 600; }
	.name:hover { text-decoration: underline; text-underline-offset: 3px; }
	.found :global(button) { flex: none; }
</style>
