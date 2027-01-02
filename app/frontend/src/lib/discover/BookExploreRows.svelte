<script lang="ts">
	import { onMount } from 'svelte';
	import { api, message } from '#lib/core/api.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { serverWords } from '#lib/core/i18n/server-words.ts';
	import { refreshInbox } from '#lib/core/inbox.svelte.ts';
	import { to } from '#lib/core/paths.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import type { Ask } from '#lib/core/types.ts';
	import type { BookForm } from '#lib/core/types-system.ts';
	import EmptyState from '#lib/ui/EmptyState.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import LoadError from '#lib/ui/LoadError.svelte';
	import PosterCard from '#lib/ui/PosterCard.svelte';
	import Shelf from '#lib/ui/Shelf.svelte';
	import { AskBookDialog, type AskBook } from '#lib/requests/index.ts';
	import BookAddDialog from './BookAddDialog.svelte';
	import { inLibrary, type BookSearchHit } from './search-cards.svelte.ts';

	interface BookExploreRow {
		id: string;
		subject?: string;
		title: string;
		reason?: string;
		items: BookSearchHit[];
	}

	function shelfTitle(row: BookExploreRow): string {
		if (row.id.startsWith('bookset:') && row.subject) return t('books.moreIn', { name: row.subject });
		if (row.id.startsWith('author:') && row.subject) return t('books.moreBy', { name: row.subject });
		if (row.id === 'explore:books') return t('books.explore.featuredTitle');
		if (row.id === 'library:books') return t('books.explore.inLibraryTitle');
		return serverWords(row.title);
	}

	function shelfReason(row: BookExploreRow): string | undefined {
		if (row.id.startsWith('bookset:')) return t('books.explore.notInLibraryReason');
		if (row.id.startsWith('author:')) return t('books.explore.fromAuthorReason');
		if (row.id === 'explore:books') return t('books.explore.featuredReason');
		if (row.id === 'library:books') return t('books.explore.inLibraryReason');
		return row.reason ? serverWords(row.reason) : undefined;
	}

	let {
		manage,
		mayAsk,
		onadded
	}: {
		manage: boolean;
		mayAsk: boolean;
		onadded?: () => void;
	} = $props();

	let rows = $state<BookExploreRow[] | null>(null);
	let sourceNote = $state('');
	let error = $state('');
	let busy = $state(false);
	let addSheet: ReturnType<typeof BookAddDialog> | undefined = $state();
	let askSheet: ReturnType<typeof AskBookDialog> | undefined = $state();

	async function load() {
		busy = true;
		error = '';
		try {
			const r = await api.get<{ rows: BookExploreRow[]; note?: string }>('/explore/books');
			rows = r.rows ?? [];
			sourceNote = r.note ?? '';
		} catch (e) {
			error = message(e);
			if (!rows) rows = null;
		} finally {
			busy = false;
		}
	}

	onMount(() => {
		void load();
	});

	function hrefOf(b: BookSearchHit): string {
		return b.title_id ? to(`/library/${b.title_id}`) : to(`/title/book/${encodeURIComponent(b.book_id)}`);
	}

	function quick(b: BookSearchHit) {
		if (manage) {
			const forms: BookForm[] = [
				...(b.has_ebook ? (['ebook'] as const) : []),
				...(b.has_audiobook ? (['audiobook'] as const) : [])
			];
			addSheet?.open([{ id: b.id, name: b.title, year: b.year, poster: b.cover, forms, copies: [] }], true);
		} else if (mayAsk) {
			askSheet?.open({
				id: b.id,
				name: b.title,
				year: b.year,
				owned: (b.owned_formats ?? []) as BookForm[],
				asks: b.asks
			});
		}
	}

	function onAsked(_b: AskBook, r: { ask: Ask; joined: boolean }) {
		if (r.ask.state === 'approved') toasts.push(t('books.ask.approved', { name: r.ask.name }), 'ok');
		else if (r.joined) toasts.push(t('books.ask.joined', { name: r.ask.name }), 'ok');
		else toasts.push(t('books.ask.sent', { name: r.ask.name }), 'ok');
		void refreshInbox();
		void load();
	}
</script>

{#if error && !rows}
	<LoadError hasData={false} message={error} {busy} onretry={() => void load()} />
{:else if !rows}
	<section class="books-explore" data-testid="books-explore" aria-busy="true">
		{#each [0, 1] as r (r)}
			<Shelf title="" item="clamp(128px, 12vw, 168px)" waiting />
		{/each}
	</section>
{:else if rows.length === 0}
	{#if sourceNote === 'openlibrary_explore'}<p class="explore-note" role="status" data-testid="books-explore-openlibrary-note">{t('books.explore.openlibraryNote')}</p>{/if}
	<EmptyState icon="book" title={t('books.explore.emptyTitle')} text={t('books.explore.emptyText')} action={{ label: t('discover.explore.search'), href: to('/search?kind=book'), icon: 'search' }} />
{:else}
	<section class="books-explore" data-testid="books-explore">
		{#if sourceNote === 'openlibrary_explore'}<p class="explore-note" role="status" data-testid="books-explore-openlibrary-note">{t('books.explore.openlibraryNote')}</p>{/if}
		{#each rows as row (row.id)}
			<Shelf title={shelfTitle(row)} subtitle={shelfReason(row)} item="clamp(128px, 12vw, 168px)" items={row.items} key={(b) => b.book_id || b.id}>
				{#snippet card(b: BookSearchHit)}
					{@const openAsk = b.asks?.ebook ?? b.asks?.audiobook}
					<PosterCard
						title={b.title}
						href={hrefOf(b)}
						image={b.cover}
						subtitle={[b.authors?.[0], b.year ? String(b.year) : ''].filter(Boolean).join(' · ') || undefined}
						owned={b.title_id ? inLibrary : openAsk && openAsk.state !== 'turned_down' ? { state: 'requested', label: openAsk.state === 'approved' ? t('discover.searchCards.approvedWaiting') : t('discover.searchCards.requested') } : null}
						actionOnHover
					>
						{#snippet action()}
							{#if !b.title_id && (manage || mayAsk)}
								<IconButton icon="plus" label={manage ? t('books.ask.add', { name: b.title }) : t('requests.ask.title', { name: b.title })} variant="glass" size="lg" aria-haspopup="dialog" onclick={() => quick(b)} />
							{/if}
						{/snippet}
					</PosterCard>
				{/snippet}
			</Shelf>
		{/each}
	</section>
{/if}

{#if manage}
	<BookAddDialog bind:this={addSheet} onadded={() => { void load(); onadded?.(); }} />
{:else if mayAsk}
	<AskBookDialog bind:this={askSheet} onasked={onAsked} onrefused={() => void load()} />
{/if}

<style>
	.books-explore { display: flex; flex-direction: column; gap: 28px; }
	.explore-note { margin: 0 0 12px; color: var(--text-muted); font: 500 14px/1.45 var(--font-ui); }
</style>
