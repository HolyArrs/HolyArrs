<script lang="ts">
	import PageLoader from '#lib/ui/PageLoader.svelte';
	import Poster from '#lib/ui/Poster.svelte';
	import Button from '#lib/ui/Button.svelte';
	import EmptyState from '#lib/ui/EmptyState.svelte';
	import LoadError from '#lib/ui/LoadError.svelte';
	import { titleArt, LibraryToolPage } from '#lib/mediafiles/index.ts';
	import { daysUntil, partOff, whyWords, type LeavingBookCopy, type LeavingTitle } from '#lib/mediafiles/index.ts';
	import { onMount } from 'svelte';
	import { to } from '#lib/core/paths.ts';
	import { api, message } from '#lib/core/api.ts';
	import { bytes, date } from '#lib/core/format.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import { session } from '#lib/core/session.svelte.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';

	// Leaving soon: titles clean-up rules picked, soonest first. Owners and admins can Keep one; everyone else sees what to watch before it goes.

	let titles = $state<LeavingTitle[]>([]);
	let bookCopies = $state<LeavingBookCopy[]>([]);
	let loaded = $state(false);
	let error = $state('');
	let art = $state<Map<number, string>>(new Map());
	type LeavingRow =
		| { kind: 'title'; key: string; leaves_at: string; item: LeavingTitle }
		| { kind: 'book_copy'; key: string; leaves_at: string; item: LeavingBookCopy };
	const canKeep = $derived(session.can('users'));
	const visibleRows = $derived.by(() => {
		const hideBooks = partOff('books');
		const rows: LeavingRow[] = [];
		for (const x of titles) {
			if (hideBooks && x.kind === 'book') continue;
			rows.push({ kind: 'title', key: `t:${x.id}`, leaves_at: x.leaves_at, item: x });
		}
		if (!hideBooks) {
			for (const c of bookCopies) {
				rows.push({ kind: 'book_copy', key: `b:${c.version_id}`, leaves_at: c.leaves_at, item: c });
			}
		}
		rows.sort((a, b) => a.leaves_at.localeCompare(b.leaves_at));
		return rows;
	});
	const totalLeaving = $derived(visibleRows.length);

	async function load() {
		try {
			const res = await api.get<{ titles: LeavingTitle[]; book_copies?: LeavingBookCopy[] }>('/library/leaving-soon');
			titles = res.titles;
			bookCopies = res.book_copies ?? [];
			error = '';
		} catch (e) {
			error = message(e);
		} finally {
			loaded = true;
		}
	}
	onMount(() => {
		void load();
		void titleArt().then((m) => (art = m));
	});

	async function keep(id: number) {
		try {
			await api.put(`/titles/${id}/keep`, { keep: true });
			titles = titles.filter((y) => y.id !== id);
			bookCopies = bookCopies.filter((y) => y.title_id !== id);
			toasts.push(t('mediafiles.cleanup.kept'), 'ok');
		} catch (e) {
			toasts.push(t('mediafiles.cleanup.saveFailed'), 'fail', { body: message(e) });
		}
	}
</script>

<svelte:head><title>{t('mediafiles.cleanup.leavingSoon')} · HolyArrs</title></svelte:head>

<LibraryToolPage title={t('mediafiles.cleanup.leavingSoon')} count={loaded && totalLeaving ? String(totalLeaving) : ''}>
{#if error}
	<LoadError hasData={false} message={error} onretry={load} />
{:else}
<PageLoader loading={!loaded} label={t('mediafiles.cleanup.loading')}>
	<p class="note">{canKeep ? t('mediafiles.cleanup.leavingNoteStaff') : t('mediafiles.cleanup.leavingNote')}</p>
{#if totalLeaving === 0}
	<EmptyState icon="clock" title={t('mediafiles.cleanup.leavingNone')} />
{:else}
	<div class="tp-sheet">
		<ul class="tp-rows">
			{#each visibleRows as row (row.key)}
				{@const left = daysUntil(row.leaves_at)}
				{#if row.kind === 'title'}
					{@const x = row.item}
					<li class="row-item" data-testid="leaving-title">
						<span class="tp-art" style="--poster-ratio: 2 / 3"><Poster src={art.get(x.id)} name={x.name} /></span>
						<div class="grow">
							<span><a class="name" href={to(`/library/${x.id}`)}>{x.name}</a>{#if x.year}<span class="muted">{` (${x.year})`}</span>{/if}</span>
							<span class="tp-sub">{t('mediafiles.cleanup.leavesOn', { date: date(x.leaves_at) })} · {bytes(x.bytes)}</span>
							{#if canKeep}<span class="tp-sub">{whyWords(x.why)}</span>{/if}
						</div>
						<span class="left" class:soon={left <= 1}>{t('mediafiles.cleanup.daysLeft', { n: left })}</span>
						{#if canKeep}<Button size="sm" onclick={() => keep(x.id)} data-testid="leaving-keep">{t('mediafiles.cleanup.keep')}</Button>{/if}
					</li>
				{:else}
					{@const c = row.item}
					<li class="row-item" data-testid="leaving-book-copy">
						<span class="tp-art" style="--poster-ratio: 2 / 3"><Poster src={art.get(c.title_id)} name={c.name} /></span>
						<div class="grow">
							<span><a class="name" href={to(`/library/${c.title_id}`)}>{c.name}</a><span class="muted">{` · ${t(c.book_format === 'audiobook' ? 'mediafiles.cleanup.audiobook' : 'mediafiles.cleanup.ebook')}`}{#if c.parts && c.parts > 1}{` · ${t('mediafiles.cleanup.parts', { n: c.parts })}`}{/if}</span></span>
							<span class="tp-sub">{t('mediafiles.cleanup.leavesOn', { date: date(c.leaves_at) })} · {bytes(c.bytes)}</span>
							{#if canKeep}<span class="tp-sub">{whyWords(c.why)}</span>{/if}
						</div>
						<span class="left" class:soon={left <= 1}>{t('mediafiles.cleanup.daysLeft', { n: left })}</span>
						{#if canKeep}<Button size="sm" onclick={() => keep(c.title_id)} data-testid="leaving-keep">{t('mediafiles.cleanup.keep')}</Button>{/if}
					</li>
				{/if}
			{/each}
		</ul>
	</div>
{/if}
</PageLoader>
{/if}
</LibraryToolPage>

<style>
	.note { margin: 0 0 12px; color: var(--text-muted); font: var(--t-footnote); }
	.row-item { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
	.grow { flex: 1; min-width: 0; display: grid; gap: 2px; font: var(--t-callout); }
	.name { color: var(--text); font-weight: 600; text-decoration: none; overflow-wrap: anywhere; }
	.name:hover { text-decoration: underline; text-underline-offset: 3px; }
	.left { flex: none; font: var(--t-footnote); color: var(--text-muted); font-variant-numeric: tabular-nums; }
	.left.soon { color: var(--warn-text, var(--text)); }
</style>
