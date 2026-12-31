<script lang="ts">
	// Feeds the live job poller and shows it as a day column, with the jobs next in line below.
	import { onMount } from 'svelte';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import LiveDay from './LiveDay.svelte';
	import { LiveJobs } from './live-jobs.svelte.ts';
	import type { StatusRow } from './rows.ts';

	let { upcoming, recent }: { upcoming: StatusRow[]; recent: StatusRow[] } = $props();

	// A search for a whole library can leave hundreds waiting; the next few are enough.
	const MAX = 5;
	const lj = new LiveJobs();
	const next = $derived(lj.queued.slice(0, MAX));
	// The poller learns job names from the rows so live jobs get readable labels.
	$effect(() => lj.learn([...upcoming, ...recent]));
	onMount(() => {
		lj.start();
		return () => lj.stop();
	});
</script>

<div class="lv" data-testid="status-live" data-running={lj.running.length}>
	<LiveDay {lj} {upcoming} {recent} />
	{#if next.length}
		<div class="wt" data-testid="status-waiting">
			<h3 id="s-waiting">{t('health.job.waiting')}</h3>
			<ul aria-labelledby="s-waiting">
				{#each next as j (j.id)}<li>{lj.jobName(j)}</li>{/each}
			</ul>
			{#if lj.waiting > next.length}<p>{t('health.day.hidden', { count: lj.waiting - next.length })}</p>{/if}
		</div>
	{/if}
</div>

<style>
	.lv { display: flex; flex-direction: column; min-width: 0; min-height: 100%; }
	.wt { margin-top: 10px; padding-top: 10px; border-top: 1px solid var(--line); font: 500 12px/1.4 var(--font-ui); color: var(--text); }
	.wt h3 { margin: 0 0 4px; font: 600 13px/1.2 var(--font-ui); color: var(--text-muted); }
	.wt ul { margin: 0; padding: 0; list-style: none; }
	.wt li { padding: 2px 0; overflow-wrap: anywhere; }
	.wt p { margin: 2px 0 0; color: var(--text-muted); }
</style>
