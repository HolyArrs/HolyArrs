<script lang="ts">
	// The page of a book not yet in the Library (/title/book/<id>): shows cover, credits, overview and lets managers Add it or members Request it (never showing manager controls to members).
	import '#lib/ui/title-page.css';
	import { untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import ActionButton from '#lib/ui/ActionButton.svelte';
	import EmptyState from '#lib/ui/EmptyState.svelte';
	import FollowButton from '#lib/ui/FollowButton.svelte';
	import LoadError from '#lib/ui/LoadError.svelte';
	import PageLoader from '#lib/ui/PageLoader.svelte';
	import TitleHero from '#lib/ui/TitleHero.svelte';
	import { api, ApiError, message } from '#lib/core/api.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { refreshInbox } from '#lib/core/inbox.svelte.ts';
	import { to } from '#lib/core/paths.ts';
	import { session } from '#lib/core/session.svelte.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import type { BookDetailsView } from '#lib/core/types-system.ts';
	import type { Ask } from '#lib/core/types.ts';
	import { bookLength, crumbFor } from '#lib/mediafiles/index.ts';
	import { AskBookDialog, type AskBook } from '#lib/requests/index.ts';
	import BookAddDialog from './BookAddDialog.svelte';
	import { langName } from './title-words.ts';

	let { id }: { id: string } = $props();

	let book = $state<BookDetailsView | null>(null);
	let loading = $state(true);
	let missing = $state(false);
	let blocked = $state(false);
	let error = $state('');
	let turn = 0;

	const manage = $derived(session.can('manage_library'));
	const mayAsk = $derived(session.can('ask'));

	async function load() {
		const mine = ++turn;
		loading = true;
		missing = false;
		blocked = false;
		error = '';
		try {
			const got = await api.get<BookDetailsView>(`/books/details/${encodeURIComponent(id)}`);
			if (mine !== turn) return;
			if (got.title_id) {
				await goto(to(`/library/${got.title_id}`), { replaceState: true });
				return;
			}
			book = got;
		} catch (e) {
			if (mine !== turn) return;
			if (e instanceof ApiError && e.status === 404) missing = true;
			else if (e instanceof ApiError && e.status === 403) blocked = true;
			else error = message(e);
		} finally {
			if (mine === turn) loading = false;
		}
	}

	$effect(() => {
		void id;
		untrack(() => void load());
	});

	let askSheet: ReturnType<typeof AskBookDialog> | undefined = $state();
	let addSheet: ReturnType<typeof BookAddDialog> | undefined = $state();

	const year = $derived(book?.published?.slice(0, 4) ?? '');
	const writers = $derived((book?.authors ?? []).map((a) => ({ name: a.name, href: to(`/library/authors/${encodeURIComponent(a.id)}`) })));
	const mainSet = $derived(book?.series?.find((s) => s.main) ?? book?.series?.[0]);
	const length = $derived(bookLength(book?.length_ms));
	const facts = $derived([year, length].filter(Boolean));
	const back = $derived(to(crumbFor('book').path));
	const ownedForms = $derived(book?.owned_formats ?? []);
	const allRequestedOrOwned = $derived(
		!!book &&
		(['ebook', 'audiobook'] as const).every((f) => ownedForms.includes(f) || !!book?.asks?.[f]?.mine)
	);

	function openAsk() {
		if (!book) return;
		const item: AskBook = {
			id: book.id,
			name: book.title,
			year,
			lengthMs: book.length_ms,
			owned: book.owned_formats,
			asks: book.asks
		};
		askSheet?.open(item);
	}

	function openAdd() {
		if (!book) return;
		addSheet?.open([{
			id: book.id,
			name: book.title,
			year: year ? Number(year) : undefined,
			poster: book.cover,
			forms: [
				...(book.has_ebook ? (['ebook'] as const) : []),
				...(book.has_audiobook ? (['audiobook'] as const) : [])
			],
			copies: []
		}], true);
	}

	function onAsked(_b: AskBook, r: { ask: Ask; joined: boolean }) {
		if (r.ask.state === 'approved') toasts.push(t('books.ask.approved', { name: r.ask.name }), 'ok');
		else if (r.joined) toasts.push(t('books.ask.joined', { name: r.ask.name }), 'ok');
		else toasts.push(t('books.ask.sent', { name: r.ask.name }), 'ok');
		void refreshInbox();
		void load();
	}
</script>

<svelte:head><title>{book?.title ?? t('mediafiles.kinds.book')} · HolyArrs</title></svelte:head>

<article class="tp" data-testid="book-external-detail">
	{#if missing}
		<EmptyState page icon="book" title={t('books.set.notFound')} text={t('books.set.notFoundHint')} action={{ label: t('books.set.toBooks'), href: back }} />
	{:else if blocked}
		<EmptyState page icon="book" title={t('books.ask.blockedTitle')} text={t('books.ask.blockedHint')} action={{ label: t('books.set.toBooks'), href: back }} />
	{:else if error && !book}
		<LoadError hasData={false} message={error} onretry={() => void load()} />
	{:else if loading && !book}
		<PageLoader loading label={t('library.title.loading')} onretry={() => void load()} />
	{:else if book}
		<TitleHero
			title={book.title}
			authors={writers}
			tall
			cover={book.cover}
			breadcrumb={[{ href: back, label: crumbFor('book').label }, { href: to(`/title/book/${encodeURIComponent(book.book_id)}`), label: year ? `${book.title} (${year})` : book.title }]}
			crumbIcon="book"
		>
			{#snippet actions()}
				{#if manage}
					<ActionButton icon="plus" label={t('books.ask.add', { name: book!.title })} caption={t('books.ask.addButton')} primary onclick={openAdd} data-testid="hero-add-book" />
				{:else if mayAsk}
					<ActionButton
						icon={allRequestedOrOwned ? 'check' : 'plus'}
						label={t('requests.ask.title', { name: book!.title })}
						caption={allRequestedOrOwned ? t('books.ask.requested') : t('requests.ask.bare')}
						primary={!allRequestedOrOwned}
						disabled={allRequestedOrOwned}
						onclick={openAsk}
						data-testid="hero-ask-book"
					/>
				{/if}
				<FollowButton bookId={book!.book_id} kind="book" />
			{/snippet}
		</TitleHero>
		<div class="side" data-testid="title-side">
			<div class="left">
				{#if facts.length}<p class="facts">{facts.join(' · ')}</p>{/if}
				{#if book.overview}<p class="lead" data-testid="title-story" dir="auto">{book.overview}</p>{/if}
			</div>
			<dl class="credits" data-testid="book-credits">
				{#if writers.length}<div><dt>{t('books.writtenBy')}</dt><dd>{#each writers as a, i (a.href)}{i ? ', ' : ''}<a href={a.href}><bdi>{a.name}</bdi></a>{/each}</dd></div>{/if}
				{#if mainSet}<div><dt>{t('books.partOf')}</dt><dd><a href={to(`/library/bookseries/${encodeURIComponent(mainSet.id)}`)}><bdi>{mainSet.name}{mainSet.position ? `, ${t('books.bookNum', { n: mainSet.position })}` : ''}</bdi></a></dd></div>{/if}
				{#if book.narrators?.length}<div><dt>{t('books.readBy')}</dt><dd><bdi>{book.narrators.join(', ')}</bdi></dd></div>{/if}
				{#if book.language}<div><dt>{t('discover.titlePage.originalLanguage')}</dt><dd>{langName(book.language)}</dd></div>{/if}
				{#if book.genres?.length}<div><dt>{t('discover.titlePage.genres')}</dt><dd>{book.genres.slice(0, 3).join(', ')}</dd></div>{/if}
			</dl>
		</div>
	{/if}
</article>

{#if manage}
	<BookAddDialog bind:this={addSheet} onadded={() => void load()} />
{:else if mayAsk}
	<AskBookDialog bind:this={askSheet} onasked={onAsked} onrefused={() => void load()} />
{/if}

<style>
	.side { display: grid; grid-template-columns: minmax(0, 1.6fr) minmax(0, 1fr); gap: 20px 48px; align-items: start; padding-bottom: 8px; }
	.left { display: grid; gap: 18px; min-width: 0; }
	.facts { margin: 0; color: var(--text-muted); font: 500 15.5px/1.4 var(--font-ui); }
	.lead { max-width: 72ch; margin: 0; font: 400 16px/1.55 var(--font-ui); color: var(--text); white-space: pre-line; overflow-wrap: anywhere; }
	.credits { display: grid; gap: 10px; margin: 0; font: 500 14px/1.45 var(--font-ui); }
	.credits div { display: flex; flex-wrap: wrap; gap: 0 6px; }
	.credits dt { color: var(--text-muted); }
	.credits dd { margin: 0; color: var(--text); overflow-wrap: anywhere; }
	.credits a { color: inherit; text-decoration: underline; text-decoration-color: color-mix(in srgb, currentColor 40%, transparent); text-underline-offset: 3px; }
	@media (max-width: 820px) { .side { grid-template-columns: 1fr; gap: 20px; } }
</style>
