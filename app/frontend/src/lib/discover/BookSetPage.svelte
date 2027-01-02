<script lang="ts">
	// An author's page and a book series' page: one frame for both, with the books as covers on Overview and as rows on Library.
	import { tick, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { ApiError, api, message } from '#lib/core/api.ts';
	import { t, tn } from '#lib/core/i18n/i18n.svelte.ts';
	import { live } from '#lib/core/live.svelte.ts';
	import { to } from '#lib/core/paths.ts';
	import { session } from '#lib/core/session.svelte.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import { setTopCrumbs } from '#lib/core/top-crumbs.svelte.ts';
	import type { BookSetBook, BookSetView } from '#lib/core/types-system.ts';
	import { crumbFor } from '#lib/mediafiles/index.ts';
	import ActionButton from '#lib/ui/ActionButton.svelte';
	import ArtPlaceholder from '#lib/ui/ArtPlaceholder.svelte';
	import Button from '#lib/ui/Button.svelte';
	import EmptyState from '#lib/ui/EmptyState.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import KeepTick from '#lib/ui/KeepTick.svelte';
	import LibraryRow from '#lib/ui/LibraryRow.svelte';
	import LoadError from '#lib/ui/LoadError.svelte';
	import PageLoader from '#lib/ui/PageLoader.svelte';
	import PillButton from '#lib/ui/PillButton.svelte';
	import PosterCard from '#lib/ui/PosterCard.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Shelf from '#lib/ui/Shelf.svelte';
	import StatusCard from '#lib/ui/StatusCard.svelte';
	import StatusLabel from '#lib/ui/StatusLabel.svelte';
	import TitleTabs from '#lib/ui/TitleTabs.svelte';
	import { pickTab, readTab, type TitleTab } from '#lib/ui/title-tabs.ts';
	import BookAddDialog from './BookAddDialog.svelte';
	import { copyLabel } from './book-page.ts';
	import { copyCount, copyFacts, countSet, ownMark, setHead, setLine, stateLine } from './book-set.ts';

	let { what, id }: { what: 'authors' | 'bookseries'; id: string } = $props();
	const author = $derived(what === 'authors');
	const manage = $derived(session.can('manage_library'));

	let set = $state<BookSetView | null>(null);
	let error = $state('');
	let gone = $state(false);
	let busy = $state(false);
	type SetFollowState = { following: boolean; auto_add: boolean; formats: ('ebook' | 'audiobook')[] };
	let followState = $state<SetFollowState>({ following: false, auto_add: false, formats: ['ebook', 'audiobook'] });
	let followBusy = $state(false);
	let followSheetOpen = $state(false);
	let pickEbook = $state(true);
	let pickAudio = $state(true);
	let pickAutoAdd = $state(true);
	const followEndpoint = $derived(`/books/${author ? 'authors' : 'series'}/${encodeURIComponent(id)}/follow`);
	// Only the newest answer counts.
	let turn = 0;
	async function load() {
		const mine = ++turn;
		busy = true;
		try {
			const [got, fgot] = await Promise.all([
				api.get<BookSetView>(`/books/${author ? 'authors' : 'series'}/${encodeURIComponent(id)}`),
				api.get<SetFollowState>(followEndpoint).catch(() => ({ following: false, auto_add: false, formats: ['ebook', 'audiobook'] as ('ebook' | 'audiobook')[] }))
			]);
			if (mine === turn) {
				[set, error, gone] = [got, '', false];
				followState = fgot;
			}
		} catch (e) {
			if (mine !== turn) return;
			gone = e instanceof ApiError && e.status === 404;
			if (gone) set = null;
			error = message(e);
		} finally {
			if (mine === turn) busy = false;
		}
	}
	async function onFollowClick() {
		if (followBusy || !set) return;
		if (manage) {
			pickEbook = followState.formats.includes('ebook');
			pickAudio = followState.formats.includes('audiobook');
			if (!pickEbook && !pickAudio) [pickEbook, pickAudio] = [true, true];
			pickAutoAdd = followState.following ? followState.auto_add : true;
			followSheetOpen = true;
			return;
		}
		followBusy = true;
		try {
			if (followState.following) {
				followState = await api.del<SetFollowState>(followEndpoint);
				toasts.push(t('books.follow.stopped', { name: set.name }), 'ok');
			} else {
				followState = await api.put<SetFollowState>(followEndpoint, {});
				toasts.push(t('books.follow.saved', { name: set.name }), 'ok');
			}
		} catch (e) {
			toasts.push(t('books.follow.failed'), 'fail', { body: message(e) });
		} finally {
			followBusy = false;
		}
	}
	async function saveManagerFollow() {
		if (followBusy || !set) return;
		const formats: ('ebook' | 'audiobook')[] = [];
		if (pickEbook) formats.push('ebook');
		if (pickAudio) formats.push('audiobook');
		if (!formats.length) return;
		followBusy = true;
		try {
			followState = await api.put<SetFollowState>(followEndpoint, { formats, auto_add: pickAutoAdd });
			followSheetOpen = false;
			toasts.push(t('books.follow.saved', { name: set.name }), 'ok');
			await load();
		} catch (e) {
			toasts.push(t('books.follow.failed'), 'fail', { body: message(e) });
		} finally {
			followBusy = false;
		}
	}
	async function stopManagerFollow() {
		if (followBusy || !set) return;
		followBusy = true;
		try {
			followState = await api.del<SetFollowState>(followEndpoint);
			followSheetOpen = false;
			toasts.push(t('books.follow.stopped', { name: set.name }), 'ok');
		} catch (e) {
			toasts.push(t('books.follow.failed'), 'fail', { body: message(e) });
		} finally {
			followBusy = false;
		}
	}
	$effect(() => {
		void id;
		untrack(() => void load());
	});
	// A file came in or a book changed: read again, once for a burst.
	$effect(() => {
		let timer: ReturnType<typeof setTimeout> | undefined;
		const again = () => {
			clearTimeout(timer);
			timer = setTimeout(() => void load(), 1000);
		};
		const offs = [live.on('title', again), live.on('slot', again), live.on('resync', again)];
		return () => {
			clearTimeout(timer);
			offs.forEach((off) => off());
		};
	});

	const crumb = $derived({ href: to(crumbFor('book').path), label: crumbFor('book').label });
	$effect(() => {
		setTopCrumbs(crumb, set?.name ?? '');
		return () => setTopCrumbs(null);
	});

	const TABS: TitleTab[] = ['overview', 'library'];
	let tab = $state<TitleTab>(pickTab(typeof location === 'undefined' ? null : readTab(location.search), TABS, 'overview'));
	const tabs = $derived([{ v: TABS[0], label: t('discover.titleOwned.overview') }, { v: TABS[1], label: t('discover.titleOwned.library') }]);

	const open = new SvelteSet<string>();
	const keyOf = (b: BookSetBook) => b.id || String(b.title_id);
	const n = $derived(countSet(set));
	const head = $derived(setHead(n));
	const picture = $derived(set?.picture ?? (author ? undefined : set?.groups[0]?.books.find((b) => b.poster)?.poster));
	let broken = $state('');
	const groupHref = (gid?: string) => (author && gid ? to(`/library/bookseries/${gid}`) : undefined);
	const bookHref = (b: BookSetBook) => (b.title_id ? to(`/library/${b.title_id}`) : b.id ? to(`/title/book/${encodeURIComponent(b.id.replace(/^(?:holyarrs|openlibrary):/, ''))}`) : undefined);

	let saving = $state('');
	async function keep(b: BookSetBook) {
		saving = keyOf(b);
		try {
			await api.put(`/titles/${b.title_id}`, { keep_up_to_date: !b.keep_up_to_date });
			await load();
		} catch (e) {
			toasts.push(t('books.set.couldNotSave'), 'fail', { body: message(e) });
		} finally {
			saving = '';
		}
	}

	let adding: ReturnType<typeof BookAddDialog> | undefined = $state();
	let root = $state<HTMLElement>();
	const add = (b: BookSetBook) => void adding?.open([b], true);
	const addAll = () => void adding?.open(n.away);
	// The button that opened the dialog is gone with the book added, so its card or row takes the focus.
	async function added(ids: string[]) {
		await load();
		await tick();
		const at = root?.querySelector<HTMLElement>(`[data-book="${CSS.escape(ids[0])}"] :is(a[href], button.main)`);
		(ids.length === 1 && at ? at : root?.querySelector<HTMLElement>('h1'))?.focus();
	}
</script>

<svelte:head><title>{set?.name ?? t('mediafiles.kinds.book')} · HolyArrs</title></svelte:head>

{#snippet addMissing()}<PillButton icon="plus" aria-haspopup="dialog" onclick={addAll}>{t('books.set.addAll')}</PillButton>{/snippet}

{#snippet card(b: BookSetBook)}
	<div class="cell" data-book={b.id}>
		{#if manage && !b.title_id && b.id}
			<PosterCard title={b.name} image={b.poster} subtitle={setLine(b)}>
				{#snippet action()}<IconButton icon="plus" label={t('books.ask.add', { name: b.name })} variant="glass" size="lg" aria-haspopup="dialog" onclick={() => add(b)} />{/snippet}
			</PosterCard>
		{:else}<PosterCard title={b.name} href={bookHref(b)} image={b.poster} subtitle={setLine(b)} owned={ownMark(b)} />{/if}
	</div>
{/snippet}

<div class="set" bind:this={root} data-testid="bookset">
	{#if gone}
		<EmptyState page icon="book" title={t('books.set.notFound')} text={t('books.set.notFoundHint')} action={{ label: t('books.set.toBooks'), href: crumb.href }} />
	{:else if error && !set}
		<LoadError hasData={false} message={t('books.set.failed')} {busy} onretry={() => void load()} />
	{:else}
	<PageLoader loading={!set} label={t('books.set.loading')} onretry={() => void load()}>
	{#if set}
		{@const s = set}
		<header class="cline" class:book={!author}>
			<span class="photo" aria-hidden="true">{#if picture && broken !== picture}<img src={picture} alt="" decoding="async" onerror={() => (broken = picture)} data-testid="bookset-picture" />{:else}<ArtPlaceholder name={s.name} shape={author ? 'circle' : 'poster'} />{/if}</span>
			<div class="c-words">
				<h1 tabindex="-1"><bdi>{s.name}</bdi></h1>
				<p class="c-line" data-testid="bookset-line">{#if s.authors?.length}<span>{t('books.set.by')} {#each s.authors as a, i (i)}{i ? ', ' : ''}{#if a.id}<a href={to(`/library/authors/${a.id}`)}><bdi>{a.name}</bdi></a>{:else}<bdi>{a.name}</bdi>{/if}{/each}</span>{' · '}{/if}{tn('books.set.count', n.all)} · {t('books.set.inLibrary', { n: n.have })}</p>
			</div>
			<div class="acts">
				<ActionButton icon={followState.following ? 'bellOn' : 'bell'} label={followState.following ? t('ui.follow.following') : t('ui.follow.follow')} caption={followState.following ? t('ui.follow.following') : t('ui.follow.follow')} pressed={followState.following} busy={followBusy} onclick={() => void onFollowClick()} data-testid="bookset-follow" />
				{#if manage && n.away.length}
					<ActionButton icon="plus" label={t('books.set.addAll')} caption={t('books.set.addAll')} primary onclick={addAll} />
				{/if}
			</div>
		</header>
		{#if error}<LoadError hasData message={t('books.set.failed')} {busy} onretry={() => void load()} />{/if}
		{#if s.library_only}
			<p class="note" role="status" data-testid="bookset-library-only">
				{#if s.source_note === 'openlibrary_no_series'}
					{t('books.set.openlibraryNoSeries')}
				{:else}
					{t('books.set.libraryOnly')} <button type="button" class="again" disabled={busy} onclick={() => void load()}>{t('ui.loadError.tryAgain')}</button>
				{/if}
			</p>
		{/if}
		<TitleTabs {tabs} value={tab} onchange={(v) => (tab = v)} testid="bookset-tabs" label={t('books.set.tabs')} />
		{#if tab === 'overview' && s.overview}<p class="about" dir="auto" data-testid="bookset-about">{s.overview}</p>{/if}
		{#if !n.all}
			<EmptyState icon="book" title={t('books.set.empty')} text={t('books.set.emptyHint')} />
		{:else if tab === 'library'}
			<div class="pane" data-testid="lib-pane">
				<StatusCard kind={head.kind} title={head.title} sub={head.sub} actions={manage && n.away.length ? addMissing : undefined} />
				<h2 class="sect">{t('books.set.allBooks')}</h2>
				{#each s.groups as g (g.id ?? '')}
					{#if author && (g.name || s.groups.length > 1)}<h3 class="group">{#if groupHref(g.id)}<a href={groupHref(g.id)}><bdi>{g.name}</bdi></a>{:else}{g.name || t('books.set.alone')}{/if} <span>{g.books.length}</span></h3>{/if}
					<div class="list">
						{#each g.books as b (keyOf(b))}
							{@const k = keyOf(b)}
							<div data-book={b.id}>
								<LibraryRow testid="bookset-row" name={b.name} cover={b.poster} tall open={open.has(k)} ontoggle={() => (open.has(k) ? open.delete(k) : open.add(k))} {...copyCount(b)} actions={manage && !b.title_id && b.id ? [{ key: 'add', icon: 'plus', label: t('books.ask.add', { name: b.name }), title: t('books.set.add'), onclick: () => add(b) }] : []}>
									{#snippet lead()}{#if manage}<KeepTick look={b.keep_up_to_date ? 'on' : 'off'} label={t('books.set.keep', { name: b.name })} disabled={!b.title_id || saving === k} onclick={() => void keep(b)} />{/if}{/snippet}
									{#snippet note()}{[setLine(b), stateLine(b)].filter(Boolean).join(' · ')}{/snippet}
									{#if b.copies.length}
										<ul class="copies">
											{#each b.copies as c, i (i)}
												<li data-testid="bookset-copy"><Icon name={c.format === 'ebook' ? 'book' : 'headphones'} size={16} /><span class="f-name"><bdi>{copyLabel(c)}</bdi></span><span class="f-facts"><bdi>{copyFacts(c)}</bdi></span><StatusLabel tone={c.state === 'here' ? 'have' : c.state === 'soon' ? 'future' : 'missing'}>{c.state === 'here' ? t('mediafiles.state.inLibrary') : c.state === 'soon' ? t('books.state.soon') : t('mediafiles.state.missing')}</StatusLabel></li>
											{/each}
										</ul>
									{:else}<p class="bare">{stateLine(b)}{#if b.forms.length && !b.title_id}{' · '}{t(b.forms.length === 2 ? 'books.form.both' : `books.form.${b.forms[0]}`)}{/if}</p>{/if}
									{#if b.title_id}<a class="go" href={bookHref(b)} aria-label={t('books.set.openNamed', { name: b.name })}>{t('books.set.openBook')}<Icon name="chevronRight" size={15} /></a>
									{:else if manage && b.id}<button type="button" class="go" aria-haspopup="dialog" onclick={() => add(b)}>{t('books.ask.addButton')}<Icon name="plus" size={15} /></button>{/if}
								</LibraryRow>
							</div>
						{/each}
					</div>
				{/each}
			</div>
		{:else if author}
			{#each s.groups as g (g.id ?? '')}
				<Shelf title={g.name || t(s.groups.length > 1 ? 'books.set.alone' : 'books.set.allBooks')} href={groupHref(g.id)} item="clamp(128px, 12vw, 168px)" items={g.books} key={keyOf} {card} />
			{/each}
		{:else}
			<section class="block">
				<h2>{t('books.set.order')}</h2>
				<ul class="grid">{#each s.groups[0].books as b (keyOf(b))}<li>{@render card(b)}</li>{/each}</ul>
			</section>
		{/if}
		{#if s.more}<p class="note" data-testid="bookset-more">{tn('books.set.more', s.more)}</p>{/if}
	{/if}
	</PageLoader>
	{/if}
</div>
{#if manage}
	<BookAddDialog bind:this={adding} onadded={added} />
	<Sheet bind:open={followSheetOpen} title={t('books.follow.title', { name: set?.name ?? '' })}>
		<div class="follow-sheet" data-testid="bookset-follow-dialog">
			<p class="follow-label">{t('books.follow.chooseForms')}</p>
			<div class="follow-forms">
				<label class="follow-tile" class:picked={pickEbook}>
					<input type="checkbox" bind:checked={pickEbook} data-testid="follow-form-ebook" />
					<span>{t('books.form.ebook')}</span>
				</label>
				<label class="follow-tile" class:picked={pickAudio}>
					<input type="checkbox" bind:checked={pickAudio} data-testid="follow-form-audiobook" />
					<span>{t('books.form.audiobook')}</span>
				</label>
			</div>
			<label class="follow-auto">
				<input type="checkbox" bind:checked={pickAutoAdd} data-testid="follow-auto-add" />
				<span>{t('books.follow.autoAdd')}</span>
			</label>
			<div class="follow-acts">
				{#if followState.following}
					<Button variant="plain" disabled={followBusy} onclick={() => void stopManagerFollow()} data-testid="follow-stop">{t('books.follow.stop')}</Button>
				{/if}
				<Button variant="primary" disabled={followBusy || (!pickEbook && !pickAudio)} onclick={() => void saveManagerFollow()} data-testid="follow-save">{followState.following ? t('books.follow.update') : t('books.follow.save')}</Button>
			</div>
		</div>
	</Sheet>
{/if}

<style>
	.set { --gap: 32px; display: flex; flex-direction: column; gap: var(--gap); padding-bottom: 48px; min-width: 0; }
	h1 { margin: 0; font: 800 clamp(30px, 3vw, 40px)/1.08 var(--font-display); letter-spacing: -.03em; text-wrap: balance; overflow-wrap: anywhere; }
	h1:focus { outline: none; }
	h2 { margin: 0; font: var(--t-title2); }
	.cline { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: end; gap: 20px; padding-top: 8px; }
	.photo { position: relative; display: block; width: 136px; height: 136px; overflow: hidden; border-radius: 50%; background: var(--surface-2); box-shadow: 0 4px 12px color-mix(in srgb, var(--shade, #000) 18%, transparent); }
	.photo img { display: block; width: 100%; height: 100%; object-fit: cover; }
	.book .photo { width: 112px; height: 168px; border-radius: var(--r-card); }
	.c-words { display: flex; flex-direction: column; gap: 6px; min-width: 0; padding-bottom: 8px; }
	.c-line { margin: 0; color: var(--text-muted); font: 600 15px/1.4 var(--font-ui); overflow-wrap: anywhere; }
	.c-line a, .group a { color: inherit; text-decoration: underline; text-decoration-color: color-mix(in srgb, currentColor 40%, transparent); text-underline-offset: 3px; }
	.c-line a:hover, .group a:hover { text-decoration-color: currentColor; }
	.acts { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; padding-bottom: 8px; }
	.about { max-width: 72ch; margin: 0; font: 400 16px/1.55 var(--font-ui); white-space: pre-line; overflow-wrap: anywhere; }
	.note { margin: 0; color: var(--text-muted); font: 500 14px/1.45 var(--font-ui); }
	.again { min-height: 32px; padding: 0 4px; border: 0; background: none; color: var(--accent-text); font: inherit; font-weight: 600; cursor: pointer; }
	.block { display: grid; gap: 16px; }
	.grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(clamp(128px, 12vw, 168px), 1fr)); gap: 24px 16px; margin: 0; padding: 0; list-style: none; }
	.cell, .grid li { min-width: 0; }
	.pane { display: grid; align-content: start; min-width: 0; }
	.sect { margin: 32px 0 12px; }
	.group { display: flex; align-items: center; gap: 8px; min-height: 32px; margin: 12px 0 4px; font: 600 15px/1.3 var(--font-ui); overflow-wrap: anywhere; }
	.group span { color: var(--text-muted); }
	.list { display: grid; gap: 8px; }
	.list > div { min-width: 0; }
	.copies { display: grid; margin: 0; padding: 4px 8px; list-style: none; }
	.copies li { display: grid; grid-template-columns: 24px minmax(90px, auto) minmax(0, 1fr) auto; align-items: center; gap: 12px; min-height: 42px; padding: 4px 8px; font: 500 14px/1.3 var(--font-ui); }
	.copies li > :global(svg) { justify-self: end; color: var(--text-muted); }
	.f-name, .f-facts { min-width: 0; overflow-wrap: anywhere; }
	.f-facts, .bare { color: var(--text-muted); }
	.bare { margin: 0; padding: 14px 20px; font: 500 14px/1.4 var(--font-ui); }
	.go { display: flex; align-items: center; justify-content: flex-end; gap: 4px; width: 100%; min-height: var(--tap); padding: 0 16px; border: 0; border-top: .5px solid color-mix(in srgb, var(--text) 8%, transparent); background: none; color: var(--accent-text); font: 600 14px/1 var(--font-ui); text-decoration: none; cursor: pointer; }
	.go:focus-visible { outline: none; box-shadow: inset 0 0 0 2px var(--accent-text); }
	.follow-sheet { display: flex; flex-direction: column; gap: 16px; }
	.follow-label { margin: 0; font: 600 14px/1.3 var(--font-ui); color: var(--text-muted); }
	.follow-forms { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; }
	.follow-tile { display: flex; align-items: center; gap: 10px; min-height: 48px; padding: 10px 14px; border: 1.5px solid var(--border); border-radius: var(--r-card); font: 600 15px/1.2 var(--font-ui); cursor: pointer; }
	.follow-tile.picked { border-color: var(--accent); background: color-mix(in srgb, var(--accent) 10%, transparent); }
	.follow-auto { display: flex; align-items: center; gap: 10px; font: 500 14px/1.3 var(--font-ui); cursor: pointer; }
	.follow-acts { display: flex; justify-content: flex-end; gap: 10px; padding-top: 4px; }
	@media (max-width: 767px) {
		.set { --gap: 24px; }
		.cline { grid-template-columns: minmax(0, 1fr); justify-items: center; text-align: center; gap: 12px; }
		.photo { width: 112px; height: 112px; }
		.c-words { align-items: center; padding: 0; }
		.acts { justify-content: center; padding: 0; }
		.grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
		.copies li { grid-template-columns: 24px minmax(0, 1fr) auto; gap: 2px 8px; }
		.f-facts { grid-column: 2 / -1; grid-row: 2; }
		.f-facts:empty { display: none; }
		.again { min-height: 44px; }
	}
</style>
