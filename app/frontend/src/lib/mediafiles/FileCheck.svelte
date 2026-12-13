<script lang="ts">
	// Check files against disk: what the Library folder's records say, and what is really there. Looking changes nothing; each fix is asked about first and no file is ever touched.
	import Button from '#lib/ui/Button.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Skeleton from '#lib/ui/Skeleton.svelte';
	import Isolated from '#lib/ui/Isolated.svelte';
	import { ask } from '#lib/ui/ask.svelte.ts';
	import { checkDisk, fixDisk, matches, removeTitles, type DiskReport } from './disk-check.ts';
	import { message } from '../core/api.ts';
	import { toasts } from '../core/toasts.svelte.ts';
	import { appLocale, ltr, t } from '#lib/core/i18n/i18n.svelte.ts';

	let { folderId, name, onclose }: { folderId: number; name: string; onclose: () => void } = $props();

	let open = $state(true);
	let report = $state<DiskReport | null>(null);
	let error = $state('');
	let busy = $state(false);
	let picked = $state<number[]>([]);

	const n = (v: number) => v.toLocaleString(appLocale());

	async function load() {
		error = '';
		report = null;
		picked = [];
		try {
			report = await checkDisk(folderId);
		} catch (e) {
			error = message(e);
		}
	}
	$effect(() => {
		if (folderId) void load();
	});

	async function run(question: string, yes: string, act: () => Promise<void>, danger = false) {
		if (!(await ask(question, { yes, danger }))) return;
		busy = true;
		try {
			await act();
			await load();
		} catch (e) {
			toasts.push(message(e), 'fail');
		} finally {
			busy = false;
		}
	}

	function markMissing() {
		const r = report;
		if (!r) return;
		const warning = r.empty ? `${t('library.disk.emptyWarning')} ` : '';
		void run(
			warning + t('library.disk.confirmMissing', { n: n(r.gone.length) }),
			t('library.disk.markMissing'),
			async () => {
				const done = await fixDisk(folderId, { missing: r.gone.map((e) => e.file_id), folder_empty: r.empty });
				toasts.push(t('library.disk.marked', { n: n(done.missing) }), 'ok');
			},
			r.empty
		);
	}

	function markFound() {
		const r = report;
		if (!r) return;
		void run(t('library.disk.confirmFound', { n: n(r.back.length) }), t('library.disk.markFound'), async () => {
			const done = await fixDisk(folderId, { present: r.back.map((e) => e.file_id) });
			toasts.push(t('library.disk.marked', { n: n(done.present) }), 'ok');
		});
	}

	function remove() {
		const r = report;
		if (!r || !picked.length) return;
		const ids = [...picked];
		const warning = r.empty ? `${t('library.disk.emptyWarning')} ` : '';
		void run(
			warning + t('library.disk.confirmRemove', { n: n(ids.length) }),
			t('library.disk.remove'),
			async () => {
				const done = await removeTitles(ids);
				const left = [...done.protected, ...done.failed.map((f) => f.name ?? '')].filter(Boolean);
				toasts.push(t('library.disk.removed', { n: n(done.applied) }), left.length ? 'warn' : 'ok', { body: left.length ? t('library.disk.notRemoved', { names: left.join(', ') }) : undefined });
			},
			true
		);
	}
</script>

<Sheet bind:open title={t('library.disk.title')} description={t('library.disk.intro', { name })} size="lg" {onclose}>
	<div class="disk" data-testid="disk-sheet">
		{#if error}
			<p class="tp-msg bad" role="alert">{error}</p>
		{:else if !report}
			<Skeleton lines={4} />
		{:else if report.reason}
			<p class="tp-msg bad" role="alert" data-testid="disk-unreadable">{t('library.disk.unreadable')}</p>
		{:else}
			{#if report.empty}<p class="tp-msg bad" role="alert" data-testid="disk-empty">{t('library.disk.emptyWarning')}</p>{/if}
			<p class="small muted">{t('library.disk.checked', { n: n(report.checked) })}{#if report.unread} {t('library.disk.unread', { n: n(report.unread) })}{/if}</p>
			{#if matches(report)}<p class="tp-note" data-testid="disk-ok">{t('library.disk.ok')}</p>{/if}
			{#each [{ key: 'gone', rows: report.gone, total: report.gone_total, head: t('library.disk.gone', { n: n(report.gone_total) }), label: t('library.disk.markMissing'), act: markMissing }, { key: 'back', rows: report.back, total: report.back_total, head: t('library.disk.back', { n: n(report.back_total) }), label: t('library.disk.markFound'), act: markFound }] as s (s.key)}
				{#if s.total}
					<section data-testid="disk-{s.key}">
						<h3 class="h3">{s.head}</h3>
						<ul class="rows">
							{#each s.rows as e (e.file_id)}
								<li><span>{e.title}</span><span class="mono path"><Isolated text={ltr(e.path)} /></span></li>
							{/each}
						</ul>
						{#if s.total > s.rows.length}<p class="small muted">{t('library.disk.more', { n: n(s.total - s.rows.length) })}</p>{/if}
						<Button onclick={s.act} disabled={busy} data-testid="disk-fix-{s.key}">{s.label}</Button>
					</section>
				{/if}
			{/each}
			{#if report.titles_total}
				<section data-testid="disk-titles">
					<h3 class="h3">{t('library.disk.titles', { n: n(report.titles_total) })}</h3>
					<p class="small muted">{t('library.disk.titlesHint')}</p>
					<ul class="rows">
						{#each report.titles as x (x.id)}
							<li><label><input type="checkbox" value={x.id} bind:group={picked} disabled={busy} /><span>{x.name}</span></label></li>
						{/each}
					</ul>
					{#if report.titles_total > report.titles.length}<p class="small muted">{t('library.disk.more', { n: n(report.titles_total - report.titles.length) })}</p>{/if}
					<div class="row">
						<Button onclick={() => (picked = report?.titles.map((x) => x.id) ?? [])} disabled={busy} data-testid="disk-all">{t('library.disk.tickAll')}</Button>
						<Button variant="primary" onclick={remove} disabled={busy || !picked.length} data-testid="disk-remove">{t('library.disk.remove')}</Button>
					</div>
				</section>
			{/if}
			{#if report.no_files}<p class="small muted" data-testid="disk-no-files">{t('library.disk.noFiles', { n: n(report.no_files) })}</p>{/if}
		{/if}
	</div>
	{#snippet footer()}
		<Button onclick={() => void load()} disabled={busy || (!report && !error)}>{t('library.disk.again')}</Button>
		<Button onclick={() => ((open = false), onclose())}>{t('library.disk.close')}</Button>
	{/snippet}
</Sheet>

<style>
	.disk { display: flex; flex-direction: column; gap: 16px; min-width: 0; }
	section { display: flex; flex-direction: column; align-items: flex-start; gap: 8px; min-width: 0; }
	.row { display: flex; flex-wrap: wrap; gap: 8px; }
	.rows { list-style: none; margin: 0; padding: 0; width: 100%; max-height: 260px; overflow-y: auto; }
	.rows li { display: flex; flex-direction: column; align-items: flex-start; text-align: start; gap: 2px; padding: 8px 0; border-bottom: 1px solid var(--line); min-width: 0; overflow-wrap: anywhere; }
	.rows label { display: flex; align-items: center; gap: 8px; }
	.path { color: var(--text-muted); }
</style>
