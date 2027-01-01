<!-- Slide-over sheet showing the unified lifecycle trace for a title or slot. -->
<script lang="ts">
	import { api, message } from '#lib/core/api.ts';
	import { ago, bytes } from '#lib/core/format.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { to } from '#lib/core/paths.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import { whyWords } from './search-outcome.ts';
	import Icon from './Icon.svelte';
	import Sheet from './Sheet.svelte';

	type TraceSource = { id?: number; name?: string; why?: string };
	type TraceReject = { reason: string; count: number };
	type TraceCandidate = {
		release_id?: number;
		title: string;
		source?: string;
		size_bytes?: number;
		seeders?: number | null;
		score: number;
		reasons?: string[];
	};
	type TraceAction = {
		id: string;
		label: string;
		kind: 'search' | 'link';
		href?: string;
		primary?: boolean;
	};
	type TraceStep = {
		stage: string;
		state: 'done' | 'blocked' | 'warn' | 'pending';
		at?: string;
		summary: string;
		note?: string;
		sources?: TraceSource[];
		reject_summary?: TraceReject[];
		candidates?: TraceCandidate[];
	};
	type TitleTrace = {
		title_id: number;
		slot_id?: number;
		admin: boolean;
		verdict: {
			stage: string;
			status: 'done' | 'blocked' | 'warn' | 'pending';
			headline: string;
			since?: string;
		};
		actions?: TraceAction[];
		steps: TraceStep[];
	};

	let {
		open = $bindable(false),
		titleId,
		slotId
	}: {
		open?: boolean;
		titleId: number;
		slotId?: number;
	} = $props();

	let trace = $state<TitleTrace | null>(null);
	let loading = $state(false);
	let acting = $state(false);
	let err = $state('');
	let tick = $state(0);

	const stageLabels: Record<string, string> = {
		request: 'ui.trace.stage.request',
		search: 'ui.trace.stage.search',
		scoring: 'ui.trace.stage.scoring',
		download: 'ui.trace.stage.download',
		import: 'ui.trace.stage.import',
		subtitles: 'ui.trace.stage.subtitles',
		media_server: 'ui.trace.stage.mediaServer'
	};

	$effect(() => {
		const _refresh = tick;
		if (!open || !titleId) return;
		let live = true;
		loading = true;
		err = '';
		const path = slotId ? `/titles/${titleId}/trace?slot_id=${slotId}` : `/titles/${titleId}/trace`;
		api
			.get<TitleTrace>(path)
			.then((r) => {
				if (live) trace = r;
			})
			.catch((e) => {
				if (live) err = message(e);
			})
			.finally(() => {
				if (live) loading = false;
			});
		return () => {
			live = false;
		};
	});

	function stageLabel(stage: string): string {
		const key = stageLabels[stage];
		return key ? t(key) : stage;
	}

	async function runSearch() {
		if (!titleId || acting) return;
		acting = true;
		try {
			await api.post(`/titles/${titleId}/search`, {});
			toasts.push(t('ui.trace.searchStarted'), 'ok');
			tick++;
		} catch (e) {
			toasts.push(t('ui.trace.searchFailed'), 'fail', { body: message(e) });
		} finally {
			acting = false;
		}
	}

	async function copySummary() {
		if (!trace) return;
		const lines = [
			`${trace.verdict.headline} (${stageLabel(trace.verdict.stage)}: ${trace.verdict.status})`,
			...trace.steps.map((s) => `- ${stageLabel(s.stage)} [${s.state}]: ${s.summary}${s.note ? ` (${s.note})` : ''}`)
		];
		try {
			await navigator.clipboard.writeText(lines.join('\n'));
			toasts.push(t('ui.trace.copied'), 'ok');
		} catch {
			toasts.push(t('ui.trace.copyFailed'), 'fail');
		}
	}
</script>

<Sheet bind:open title={t('ui.trace.title')} description={t('ui.trace.description')} placement="side" size="md">
	{#if loading && !trace}
		<p class="muted" data-testid="trace-loading">{t('ui.trace.loading')}</p>
	{:else if err}
		<p class="err" data-testid="trace-error">{err}</p>
	{:else if trace}
		<div class="verdict {trace.verdict.status}" data-testid="trace-verdict">
			<span class="kicker">{t('ui.trace.verdict')}</span>
			<b>{trace.verdict.headline}</b>
			{#if trace.verdict.since}
				<small>{t('ui.trace.since', { when: ago(trace.verdict.since) })}</small>
			{/if}
			{#if trace.admin && trace.actions?.length}
				<div class="actions" data-testid="trace-actions">
					{#each trace.actions as a (a.id)}
						{#if a.kind === 'search'}
							<button type="button" class="act" class:primary={a.primary} disabled={acting} onclick={() => void runSearch()}>
								{a.label}
							</button>
						{:else if a.href}
							<a class="act" class:primary={a.primary} href={to(a.href)} onclick={() => (open = false)}>
								{a.label}
							</a>
						{/if}
					{/each}
				</div>
			{/if}
		</div>

		<ol class="timeline" data-testid="trace-steps">
			{#each trace.steps as step (step.stage)}
				<li class="step {step.state}">
					<span class="node" aria-hidden="true">
						{#if step.state === 'done'}
							<Icon name="check" size={12} />
						{:else if step.state === 'blocked' || step.state === 'warn'}
							<Icon name="alert" size={12} />
						{/if}
					</span>
					<div class="body">
						<div class="hd">
							<b class:pending={step.state === 'pending'}>{stageLabel(step.stage)}</b>
							<span class="at">{step.at ? ago(step.at) : t('ui.trace.waiting')}</span>
						</div>
						<p class="sum">{step.summary}</p>
						{#if trace.admin && step.sources?.length}
							<div class="chips">
								{#each step.sources as s, i (s.id ?? i)}
									<span class="chip">
										{#if s.id}
											<a href={to('/settings/sources/' + s.id)}>{s.name ?? t('ui.trace.sourceFallback')}</a>
										{:else}
											{s.name ?? t('ui.trace.sourceFallback')}
										{/if}
										{#if s.why} · {whyWords(s.why)}{/if}
									</span>
								{/each}
							</div>
						{/if}
						{#if trace.admin && step.reject_summary?.length}
							<div class="detail-box" data-testid="trace-reject-summary">
								<div class="box-title">{t('ui.trace.rejectHeading')}</div>
								{#each step.reject_summary as r (r.reason)}
									<div class="reason-row">
										<span>{r.reason}</span>
										<span class="count">{r.count}</span>
									</div>
								{/each}
							</div>
						{/if}
						{#if trace.admin && step.candidates?.length}
							<div class="detail-box" data-testid="trace-candidates">
								<div class="box-title">{t('ui.trace.candidatesHeading')}</div>
								{#each step.candidates as c, i (c.release_id ?? i)}
									<div class="cand">
										<div class="cand-title">{c.title}</div>
										<div class="cand-meta">
											{#if c.source}{c.source} · {/if}{#if c.size_bytes}{bytes(c.size_bytes)} · {/if}{#if c.seeders != null}{t('ui.trace.seeders', { n: c.seeders })} · {/if}{t('ui.trace.score', { n: c.score })}
										</div>
										{#if c.reasons?.length}
											<div class="cand-why">{c.reasons.join(' · ')}</div>
										{/if}
									</div>
								{/each}
							</div>
						{/if}
						{#if trace.admin && step.note}
							<p class="note">{step.note}</p>
						{/if}
					</div>
				</li>
			{/each}
		</ol>
	{/if}

	{#snippet footer()}
		<div class="foot">
			<button type="button" class="act" disabled={loading} onclick={() => tick++}>{t('ui.trace.refresh')}</button>
			{#if trace}
				<button type="button" class="act" onclick={() => void copySummary()}>{t('ui.trace.copy')}</button>
			{/if}
		</div>
	{/snippet}
</Sheet>

<style>
	.muted { color: var(--text-muted); font-size: 13.5px; }
	.err { color: var(--danger-text, #ef4444); font-size: 13.5px; }

	.verdict {
		display: flex;
		flex-direction: column;
		gap: 4px;
		padding: 12px 14px;
		margin-bottom: 18px;
		border-radius: calc(10px * var(--radius-scale, 1));
		border: 1px solid var(--line);
		background: var(--surface-2, var(--surface));
	}
	.verdict.blocked { border-color: color-mix(in srgb, var(--danger-text, #ef4444) 45%, transparent); background: color-mix(in srgb, var(--danger-text, #ef4444) 10%, transparent); }
	.verdict.warn { border-color: color-mix(in srgb, var(--warn-text, #e9a400) 45%, transparent); background: color-mix(in srgb, var(--warn-text, #e9a400) 10%, transparent); }
	.verdict.done { border-color: color-mix(in srgb, var(--ok-text, #22c55e) 40%, transparent); background: color-mix(in srgb, var(--ok-text, #22c55e) 10%, transparent); }
	.kicker { font-size: 11px; font-weight: 700; text-transform: uppercase; letter-spacing: 0.05em; color: var(--text-muted); }
	.verdict b { font-size: 14.5px; font-weight: 600; color: var(--text); }
	.verdict small { font-size: 12px; color: var(--text-muted); }

	.actions { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 10px; }
	.act {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		padding: 6px 11px;
		border-radius: calc(8px * var(--radius-scale, 1));
		border: 1px solid var(--line);
		background: var(--surface);
		color: var(--text);
		font: 500 12.5px/1.2 var(--font-ui);
		text-decoration: none;
		cursor: pointer;
	}
	.act:hover:not(:disabled) { background: var(--surface-2, var(--surface)); }
	.act:disabled { opacity: 0.6; cursor: default; }
	.act.primary { background: var(--accent); border-color: var(--accent); color: var(--text-on-red, #fff); }
	.act.primary:hover:not(:disabled) { filter: brightness(1.06); }

	.timeline { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; }
	.step { display: grid; grid-template-columns: 24px 1fr; gap: 12px; position: relative; padding-bottom: 16px; }
	.step:last-child { padding-bottom: 0; }
	.step:not(:last-child)::before { content: ''; position: absolute; inset-inline-start: 11px; top: 24px; bottom: 0; width: 2px; background: var(--line); }

	.node {
		width: 24px;
		height: 24px;
		border-radius: 50%;
		display: grid;
		place-items: center;
		background: var(--surface-2, var(--surface));
		border: 2px solid var(--line);
		color: var(--text-muted);
		z-index: 1;
	}
	.step.done .node { border-color: var(--ok-text, #22c55e); color: var(--ok-text, #22c55e); }
	.step.blocked .node { border-color: var(--danger-text, #ef4444); color: var(--danger-text, #ef4444); }
	.step.warn .node { border-color: var(--warn-text, #e9a400); color: var(--warn-text, #e9a400); }

	.body { min-width: 0; }
	.hd { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; }
	.hd b { font-size: 13.5px; font-weight: 600; color: var(--text); }
	.hd b.pending { color: var(--text-muted); font-weight: 500; }
	.at { font-size: 11.5px; color: var(--text-muted); white-space: nowrap; }
	.sum { margin: 2px 0 0; font-size: 13px; color: var(--text-muted); overflow-wrap: anywhere; }

	.chips { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 6px; }
	.chip { font-size: 11.5px; padding: 2px 8px; border-radius: 999px; border: 1px solid var(--line); color: var(--text-muted); }
	.chip a { color: inherit; text-decoration: underline; text-underline-offset: 2px; }

	.detail-box {
		margin-top: 8px;
		padding: 10px 12px;
		border-radius: calc(8px * var(--radius-scale, 1));
		border: 1px solid var(--line);
		background: var(--surface-2, var(--surface));
		font-size: 12px;
	}
	.box-title { font-weight: 600; color: var(--text); margin-bottom: 6px; }
	.reason-row { display: flex; justify-content: space-between; gap: 10px; padding: 2px 0; color: var(--text-muted); }
	.count { font-variant-numeric: tabular-nums; font-weight: 600; color: var(--text); }
	.cand { padding: 7px 0; border-top: 1px solid var(--line); }
	.cand:first-of-type { border-top: 0; padding-top: 0; }
	.cand:last-child { padding-bottom: 0; }
	.cand-title { font-family: var(--font-mono, ui-monospace, monospace); font-size: 11.5px; color: var(--text); overflow-wrap: anywhere; }
	.cand-meta { color: var(--text-muted); margin-top: 2px; }
	.cand-why { color: var(--danger-text, #ef4444); margin-top: 2px; }

	.note {
		margin: 6px 0 0;
		padding: 8px 10px;
		border-radius: calc(8px * var(--radius-scale, 1));
		border: 1px solid var(--line);
		background: var(--surface-2, var(--surface));
		font-size: 12px;
		color: var(--text-muted);
		overflow-wrap: anywhere;
	}
	.foot { display: flex; justify-content: space-between; gap: 8px; width: 100%; }
</style>
