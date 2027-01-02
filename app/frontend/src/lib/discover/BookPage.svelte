<script lang="ts">
	// The page of a book in the Library: the same tabs as a movie's, with its copies side by side and the other books of its book series and author.
	import '#lib/ui/title-page.css';
	import { untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import ActionButton from '#lib/ui/ActionButton.svelte';
	import FollowButton from '#lib/ui/FollowButton.svelte';
	import LoadError from '#lib/ui/LoadError.svelte';
	import PageLoader from '#lib/ui/PageLoader.svelte';
	import PosterCard from '#lib/ui/PosterCard.svelte';
	import Shelf from '#lib/ui/Shelf.svelte';
	import TitleHero from '#lib/ui/TitleHero.svelte';
	import TitleInfoMenu from '#lib/ui/TitleInfoMenu.svelte';
	import TitleTabs from '#lib/ui/TitleTabs.svelte';
	import { createLibraryLanding } from '#lib/ui/library-landing.ts';
	import { theme as look, usePoster } from '#lib/accounts/index.ts';
	import { artName, authorNames, bookForms, bookLength, booksetText, crumbFor } from '#lib/mediafiles/index.ts';
	import { api } from '#lib/core/api.ts';
	import { ago, bytes } from '#lib/core/format.ts';
	import { serverWords } from '#lib/core/i18n/server-words.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { refreshInbox } from '#lib/core/inbox.svelte.ts';
	import { to } from '#lib/core/paths.ts';
	import { session } from '#lib/core/session.svelte.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import type { BookForm, BookPageView, BookShelf, BookShelvesView } from '#lib/core/types-system.ts';
	import type { Ask, LibraryFolder, PickRulesView, TitleView } from '#lib/core/types.ts';
	import { AskBookDialog, type AskBook } from '#lib/requests/index.ts';
	import { bookHead, copyLength, outWords, readersOf, shelfLine, shelfMark } from './book-page.ts';
	import { createOwnedTitle } from './title-owned.svelte.ts';
	import { langName } from './title-words.ts';
	import TitleLibrary from './TitleLibrary.svelte';
	import TitleOwnedSheets from './TitleOwnedSheets.svelte';

	let { title, backHref }: { title: TitleView; backHref?: string } = $props();

	const own = createOwnedTitle();
	const land = createLibraryLanding(() => own.landOnOpen);
	const o = $derived(own.owned ?? title);
	const id = untrack(() => title.id);
	void own.loadOwned(id);

	let page = $state<BookPageView | null>(null);
	let pageFailed = $state(false);
	let shelves = $state<BookShelvesView | null>(null);
	let shelvesFailed = $state(false);
	// Only the newest answer counts.
	let turn = 0;
	async function loadPage() {
		const mine = ++turn;
		try {
			const p = await api.get<BookPageView>(`/titles/${id}/book`);
			if (mine === turn) [page, pageFailed] = [p, false];
		} catch {
			if (mine === turn) pageFailed = true;
		}
	}
	async function loadShelves() {
		shelvesFailed = false;
		try {
			shelves = await api.get<BookShelvesView>(`/titles/${id}/book/shelves`);
		} catch {
			shelvesFailed = true;
		}
	}
	// The page's own record comes anew with every live update, and the copies follow it.
	$effect(() => {
		void own.owned;
		untrack(() => void loadPage());
	});
	// Another match is another book: its shelves too.
	const match = $derived(o.ids?.holyarrs ?? o.ids?.openlibrary ?? '');
	$effect(() => {
		void match;
		untrack(() => void loadShelves());
	});

	let folders = $state<LibraryFolder[]>([]);
	let rules = $state<PickRulesView[]>([]);
	$effect(() => {
		if (!own.manage) return;
		void api.get<{ library_folders: LibraryFolder[] }>('/library-folders').then((r) => (folders = r.library_folders), () => {});
		void api.get<{ pick_rules: PickRulesView[] }>('/pick-rules').then((r) => (rules = r.pick_rules), () => {});
	});

	const cover = $derived(o.artwork[0]);
	// "Accent from the poster": the cover colours the buttons and links while the page is open.
	$effect(() => {
		if (!look.posterAccent || !cover) return;
		const img = new Image();
		img.crossOrigin = 'anonymous';
		img.onload = () => usePoster(img);
		img.src = cover;
		return () => {
			img.onload = null;
			usePoster(null);
		};
	});

	const authors = $derived(authorNames(o));
	const writers = $derived((o.book?.authors ?? []).map((a) => ({ name: a.name, href: to(`/library/authors/${a.id}`) })));
	const bookset = $derived(o.book?.series ? to(`/library/bookseries/${o.book.series.id}`) : '');
	const readers = $derived(readersOf(page));
	const audio = $derived(page?.copies.find((c) => c.format === 'audiobook'));
	const length = $derived(bookLength(copyLength(page, audio) || o.book?.length_ms));
	const facts = $derived([o.year ? String(o.year) : '', length].filter(Boolean));
	// The day of the copy that came out first, as exact as it is known.
	const first = $derived((page?.copies ?? []).filter((c) => c.out_at).sort((a, b) => Date.parse(a.out_at!) - Date.parse(b.out_at!))[0]);
	const editionIsbns = $derived([...new Set((page?.copies ?? []).flatMap((c) => page?.editions.find((e) => e.id === c.shown_id)?.isbns ?? []))]);
	const isbns = $derived(editionIsbns.length ? editionIsbns : o.ids?.isbn ? [o.ids.isbn] : []);
	const info = $derived(([
		[t('books.published'), outWords(first?.out_at, first?.out_precision) || (o.year ? String(o.year) : '')],
		[t('books.audiobookLength'), length],
		[t('discover.titlePage.originalLanguage'), langName(o.original_language)],
		['ISBN', isbns.join(', ')]
	] as [string, string][]).filter(([, v]) => v));
	const head = $derived(bookHead(o));
	const rows = $derived(shelves ? ([['books.moreIn', shelves.series, bookset || undefined], ['books.moreBy', shelves.author, writers[0]?.href]] as [string, BookShelf | undefined, string | undefined][]).flatMap(([key, s, href]) => (s ? [{ key, href, title: t(key, { name: s.name }), books: s.books }] : [])) : []);
	const back = $derived(backHref ?? to(crumbFor('book').path));
	const bookRef = $derived(o.ids?.holyarrs ? `holyarrs:${o.ids.holyarrs}` : o.ids?.openlibrary ? `openlibrary:${o.ids.openlibrary}` : '');
	const mayAsk = $derived(!own.manage && session.can('ask') && !!bookRef);
	const ownedFormats = $derived<BookForm[]>([...new Set((page?.copies ?? []).map((c) => c.format))]);
	const missingAskForm = $derived(mayAsk && (['ebook', 'audiobook'] as const).some((f) => !ownedFormats.includes(f) && !page?.asks?.[f]?.mine));
	let askSheet: ReturnType<typeof AskBookDialog> | undefined = $state();
	const matchNoteText = $derived.by(() => {
		const code = page?.match_note;
		if (!code) return '';
		if (code === 'openlibrary_unmatched' || code === 'openlibrary_ambiguous' || code === 'holyarrs_unmatched' || code === 'holyarrs_ambiguous') {
			return t(`books.matchNote.${code}`);
		}
		return serverWords(code);
	});
	function openAsk() {
		if (!bookRef) return;
		askSheet?.open({
			id: bookRef,
			name: o.name,
			year: o.year,
			lengthMs: copyLength(page, audio) || o.book?.length_ms,
			owned: ownedFormats,
			asks: page?.asks
		});
	}
	function onAsked(_b: AskBook, r: { ask: Ask; joined: boolean }) {
		if (r.ask.state === 'approved') toasts.push(t('books.ask.approved', { name: r.ask.name }), 'ok');
		else if (r.joined) toasts.push(t('books.ask.joined', { name: r.ask.name }), 'ok');
		else toasts.push(t('books.ask.sent', { name: r.ask.name }), 'ok');
		void refreshInbox();
		void loadPage();
	}
</script>

<article class="tp" data-testid="title-detail">
	<TitleHero
		title={o.name}
		authors={writers}
		tall
		{cover}
		breadcrumb={[{ href: back, label: crumbFor('book').label }, { href: to(`/library/${o.id}`), label: o.year ? `${o.name} (${o.year})` : o.name }]}
		crumbIcon="book"
		vtName={artName(o.id)}
	>
		{#snippet actions()}
			{#if own.owned}
				{@const s = own.ownState}
				<ActionButton icon={s.kind === 'have' ? 'check' : s.kind === 'downloading' ? 'download' : 'library'} label={head?.title ?? s.label} caption={s.label} primary={s.kind !== 'have'} onclick={() => own.setTab('library')} data-testid="hero-library" />
				{#if missingAskForm}<ActionButton icon="plus" label={t('requests.ask.title', { name: o.name })} caption={t('requests.ask.bare')} onclick={openAsk} data-testid="hero-ask-book" />{/if}
				<FollowButton titleId={o.id} kind="book" />
				{#if own.moreMenu.length}<TitleInfoMenu titleId={o.id} askers={[]} items={own.moreMenu} label={t('discover.titlePage.moreActions')} caption={t('discover.titlePage.more')} />{/if}
			{/if}
		{/snippet}
	</TitleHero>
	{#if own.ownedFailed}
		<LoadError hasData={false} message={t('discover.titlePage.couldNotLoadThis2')} onretry={() => void own.loadOwned(id)} />
	{/if}
	{#if matchNoteText}
		<p class="note match-note" role="status" data-testid="book-match-note">{matchNoteText}</p>
	{/if}
	{#if own.owned}
		<TitleTabs tabs={own.ownTabs} value={own.ownTab} onchange={(v) => own.setTab(v)} fallback={own.defaultTab} landing={land} />
		<TitleLibrary {own} {folders} {rules} book={{ page, failed: pageFailed, reload: loadPage }} />
		<TitleOwnedSheets {own} ondeleted={() => void goto(back)} />
	{:else if !own.ownedFailed}
		<PageLoader loading label={t('library.title.loading')} onretry={() => void own.loadOwned(id)} />
	{/if}
	{#if !(own.owned && own.ownTab !== 'overview')}
		<div class="side" data-testid="title-side">
			<div class="left">
				{#if facts.length}<p class="facts">{facts.join(' · ')}</p>{/if}
				{#if o.overview}<p class="lead" data-testid="title-story" dir="auto">{o.overview}</p>{/if}
			</div>
			<dl class="credits" data-testid="book-credits">
				{#if authors}<div><dt>{t('books.writtenBy')}</dt><dd>{#each writers as a, i (a.href)}{i ? ', ' : ''}<a href={a.href}><bdi>{a.name}</bdi></a>{/each}</dd></div>{/if}
				{#if bookset}<div data-testid="title-bookset"><dt>{t('books.partOf')}</dt><dd><a href={bookset}><bdi>{booksetText(o.book)}</bdi></a></dd></div>{/if}
				{#if readers.length}<div><dt>{t('books.readBy')}</dt><dd><bdi>{readers.join(', ')}</bdi></dd></div>{/if}
				{#if o.genres?.length}<div><dt>{t('discover.titlePage.genres')}</dt><dd>{o.genres.slice(0, 3).map((g) => serverWords(g)).join(', ')}</dd></div>{/if}
			</dl>
		</div>
		{#if shelvesFailed}
			<p class="note" role="status">{t('books.shelf.failed')} <button type="button" class="again" onclick={() => void loadShelves()}>{t('ui.loadError.tryAgain')}</button></p>
		{:else if !shelves && o.book?.authors.length}
			<Shelf title={t('books.moreBy', { name: o.book.authors[0].name })} item="clamp(128px, 12vw, 168px)" waiting />
		{/if}
		{#if shelves?.library_only}<p class="note" role="status" data-testid="shelves-library-only">{shelves.source_note === 'openlibrary_no_series' ? t('books.shelf.openlibraryNoSet') : t('books.shelf.libraryOnly')}</p>{/if}
		{#each rows as r (r.key)}
			<Shelf title={r.title} href={r.href} item="clamp(128px, 12vw, 168px)" items={r.books} key={(b) => b.id}>
				{#snippet card(b)}
					<PosterCard title={b.name} href={b.title_id ? to(`/library/${b.title_id}`) : b.id ? to(`/title/book/${encodeURIComponent(b.id.replace(/^(?:holyarrs|openlibrary):/, ''))}`) : undefined} image={b.poster} subtitle={shelfLine(b)} owned={shelfMark(b)} />
				{/snippet}
			</Shelf>
		{/each}
		<section class="atv" data-testid="title-ledger">
			<h2>{t('discover.titlePage.about')}</h2>
			<article class="card" data-testid="own-file-card">
				<h3>{head?.title ?? own.ownState.label}</h3>
				<dl class="lines">
					{#if o.size_bytes}<div><dt>{t('discover.titlePage.size')}</dt><dd>{bytes(o.size_bytes)}</dd></div>{/if}
					{#if o.added_at && bookForms(o).some((f) => f.state === 'here')}<div><dt>{t('discover.titlePage.added')}</dt><dd>{ago(o.added_at)}</dd></div>{/if}
					<div><dt>{t('discover.titlePage.keptUpToDate')}</dt><dd>{t(o.keep_up_to_date ? 'discover.titlePage.yes' : 'discover.titlePage.no')}</dd></div>
				</dl>
			</article>
			{#if info.length}
				<h3 class="info">{t('discover.titlePage.information')}</h3>
				<dl class="grid" data-testid="book-info">{#each info as [k, v] (k)}<div><dt>{k}</dt><dd>{v}</dd></div>{/each}</dl>
			{/if}
		</section>
	{/if}
</article>

{#if mayAsk}<AskBookDialog bind:this={askSheet} onasked={onAsked} onrefused={() => void loadPage()} />{/if}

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
	.credits a:hover { text-decoration-color: currentColor; }
	.note { margin: 16px 0 0; color: var(--text-muted); font: 500 14px/1.45 var(--font-ui); }
	.match-note { margin: 0 0 12px; padding: 10px 14px; border-radius: var(--r-card); background: var(--surface-2); color: var(--text); }
	.again { min-height: 32px; padding: 0 4px; border: 0; background: none; color: var(--accent-text); font: inherit; font-weight: 600; cursor: pointer; }
	/* The About band, as on a movie's page. */
	.atv { position: relative; margin-top: 32px; padding: 32px 0 40px; background: var(--atv-band); box-shadow: 0 0 0 100vmax var(--atv-band); clip-path: inset(0 -100vmax -100vmax -100vmax); --atv-band: color-mix(in srgb, var(--text) 7%, var(--bg)); --atv-card: rgb(255 255 255 / 10%); }
	:global([data-theme='light']) .atv { --atv-band: color-mix(in srgb, var(--text) 5%, var(--bg)); --atv-card: var(--bg); }
	.atv h2, .atv h3 { margin: 0 0 13px; color: var(--text); font: 700 17px/21px var(--font-ui); }
	.atv h3.info { margin-top: 22px; }
	.card { max-width: 420px; padding: 14px 16px 16px; border-radius: var(--r-card); background: var(--atv-card); }
	.card h3 { margin-bottom: 8px; }
	.lines { display: grid; gap: 2px; margin: 0; }
	.lines div { display: flex; justify-content: space-between; gap: 12px; color: var(--text-muted); font: 400 15px/20px var(--font-ui); }
	.lines dd { margin: 0; font-variant-numeric: tabular-nums; }
	.grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 20px; margin: 0; }
	.grid dt { color: var(--text); font: 400 12px/16px var(--font-ui); }
	.grid dd { margin: 0; color: var(--text-muted); font: 400 12px/16px var(--font-ui); overflow-wrap: anywhere; }
	@media (max-width: 899px) { .side { grid-template-columns: minmax(0, 1fr); } .card { max-width: none; } .grid { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 14px 16px; } }
	@media (max-width: 767px) { .again { min-height: 44px; } }
</style>
