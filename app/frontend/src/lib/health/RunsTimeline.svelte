<script lang="ts">
	// Coming up and Recent as two lists of rows, then today's runs as a day column, then the jobs next in line: that list comes and goes, so it sits under every Run now button here.
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import LiveViews from './LiveViews.svelte';
	import { LiveJobs } from './live-jobs.svelte.ts';
	import { pastResult, type StatusRow } from './rows.ts';
	import { nextRun } from './schedules.ts';
	import { ago, dateTime } from '../core/format.ts';
	import '#lib/ui/sections.css';

	let { upcoming, recent, now, canAct, busy, oncheck }: { upcoming: StatusRow[]; recent: StatusRow[]; now: number; canAct: boolean; busy: (key: string) => boolean; oncheck: (r: StatusRow) => void } = $props();

	// Five runs each way keeps the page short; the full list sits behind Show all.
	const MAX = 5;
	const up = $derived(upcoming.slice(0, MAX));
	const past = $derived(recent.slice(0, MAX));
	// A search for a whole library can leave hundreds in line; the next few are enough.
	const lj = new LiveJobs();
	const next = $derived(lj.queued.slice(0, MAX));
</script>

{#snippet run(r: StatusRow)}
	{#if canAct && r.check}<span class="sx-ac"><button type="button" class="sx-b q" disabled={busy(r.key)} aria-busy={busy(r.key)} onclick={() => oncheck(r)}>{t('health.sections.runNow')}</button></span>{/if}
{/snippet}

<div class="sx" data-testid="status-timeline">
	<section class="sx-sec" aria-labelledby="s-up">
		<div class="sx-h"><h2 id="s-up">{t('health.sx.comingUp')}</h2></div>
		<div class="sx-card">
			{#each up as r (r.key)}
				<div class="sx-row" data-key={r.key}>
					<div class="sx-tx"><b>{r.name}</b><small class:am={r.tone === 'fail' || r.tone === 'wait'}>{[r.word === t('health.job.running') ? t('health.until.now') : nextRun(r.nextRun, now), r.tone === 'fail' || r.tone === 'wait' ? r.word : ''].filter(Boolean).join(' \u00b7 ')}</small></div>
					{@render run(r)}
				</div>
			{:else}
				<div class="sx-row"><div class="sx-tx"><small>{t('health.timeline.none')}</small></div></div>
			{/each}
		</div>
	</section>

	<section class="sx-sec" aria-labelledby="s-past">
		<div class="sx-h"><h2 id="s-past">{t('health.sx.recent')}</h2></div>
		<div class="sx-card">
			{#each past as r (r.key)}
				{@const res = pastResult(r)}
				<div class="sx-row" data-key={r.key}>
					<div class="sx-tx"><b>{r.name}</b><small class:am={res.tone !== 'ok' && res.tone !== 'idle'}><time datetime={r.lastRun} title={dateTime(r.lastRun)}>{ago(r.lastRun, now)}</time>{res.tone !== 'ok' ? ' \u00b7 ' + res.word : ''}</small></div>
					{@render run(r)}
				</div>
			{:else}
				<div class="sx-row"><div class="sx-tx"><small>{t('health.sx.noneRecent')}</small></div></div>
			{/each}
		</div>
	</section>

	<section class="sx-sec" aria-labelledby="s-day">
		<div class="sx-h"><h2 id="s-day">{t('health.sx.today')}</h2></div>
		<div class="sx-card day"><LiveViews {lj} {upcoming} {recent} /></div>
	</section>

	{#if next.length}
		<section class="sx-sec" aria-labelledby="s-queued" data-testid="status-queued">
			<div class="sx-h"><h2 id="s-queued">{t('health.job.queued')}</h2></div>
			<ul class="sx-card" aria-labelledby="s-queued">
				{#each next as j (j.id)}<li class="sx-row"><div class="sx-tx"><b>{lj.jobName(j)}</b></div></li>{/each}
				{#if lj.waiting > next.length}<li class="sx-row"><div class="sx-tx"><small>{t('health.day.hidden', { count: lj.waiting - next.length })}</small></div></li>{/if}
			</ul>
		</section>
	{/if}
</div>

<style>
	.day { padding: 8px 16px 12px 20px; }
	ul { margin: 0; padding: 0; list-style: none; }
</style>
