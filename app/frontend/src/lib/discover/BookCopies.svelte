<script lang="ts">
	// The copies of a book side by side: what each one is, who reads it, how long it is, and its files; an audiobook's parts in order.
	import Icon from '#lib/ui/Icon.svelte';
	import LoadError from '#lib/ui/LoadError.svelte';
	import PillButton from '#lib/ui/PillButton.svelte';
	import { bookLength, saveClick, saveHref } from '#lib/mediafiles/index.ts';
	import { serverWords } from '#lib/core/i18n/server-words.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { bytes } from '#lib/core/format.ts';
	import type { BookPageView } from '#lib/core/types-system.ts';
	import type { SlotView, TitleView, VersionView } from '#lib/core/types.ts';
	import { addedOn } from './title-library-words.ts';
	import { copyLabel, copyLength, editionOf, editionLine, madeAs, outWords } from './book-page.ts';

	let { title, page, failed, manage = false, busy = '', onretry, onsearch, onpick }: { title: TitleView; page: BookPageView | null; failed: boolean; manage?: boolean; busy?: string; onretry: () => void; onsearch?: (slotId: number, label: string) => void; onpick?: (slotId: number, label: string) => void } = $props();

	// Why a copy has no file, in words.
	function noFile(v: VersionView, s: SlotView | undefined, out: string): string {
		if (s?.state === 'not_out_yet') return out ? t('books.comes', { date: out }) : t('books.state.soon');
		if (s && s.state !== 'wanted') return t('discover.titleLibrary.noFileYet', { state: serverWords(s.state_label) });
		return t(title.keep_up_to_date && v.keep_up_to_date ? 'books.missing' : 'books.notKept');
	}

	const cards = $derived(title.versions.map((v) => {
		const copy = page?.copies.find((c) => c.version_id === v.id);
		const slot = title.slots.find((s) => s.version_id === v.id);
		const files = copy?.files ?? [];
		const gone = files.filter((f) => f.state === 'missing').length;
		const edition = editionOf(page, copy?.shown_id);
		const length = bookLength(copyLength(page, copy));
		const types = [...new Set(files.map((f) => f.type.toUpperCase()).filter(Boolean))].join(', ');
		const size = files.reduce((n, f) => n + (f.state === 'missing' ? 0 : f.size), 0);
		const readers = edition?.narrators.length && v.book_format === 'audiobook' ? t('books.readByLine', { names: edition.narrators.join(', ') }) : '';
		return {
			id: v.id, slotId: slot?.id ?? 0, form: v.book_format, name: copyLabel(v), types, files, gone, length, readers, made: v.book_format === 'audiobook' ? madeAs(edition) : [],
			// Named only when it was picked: any other one may come.
			picked: v.book_format === 'ebook' && copy?.picked_id && edition ? editionLine(edition) : '',
			doubts: copy?.doubts ?? [], size: size ? bytes(size) : '—', added: addedOn(slot?.file?.AddedAt) || '—', none: noFile(v, slot, outWords(copy?.out_at, copy?.out_precision)),
			save: files.length === 1 && !gone ? saveHref(title.id, files[0].id) : ''
		};
	}));
</script>

<h3 class="section-head" id="h-copies">{t('books.copies')}</h3>
{#if failed && !page}
	<LoadError hasData={false} message={t('books.copies.failed')} {onretry} />
{:else}
	<ul class="copies" aria-labelledby="h-copies" aria-busy={!page}>
		{#each cards as c (c.id)}
			<li class="copy" data-testid="book-copy" data-form={c.form}>
				<p class="top"><Icon name={c.form === 'audiobook' ? 'headphones' : 'book'} size={18} /><b><bdi>{c.name}</bdi></b>
					{#if c.form === 'audiobook' && c.types}<span class="badge">{c.types}</span>{/if}
					{#if c.files.length && c.gone === c.files.length}<span class="badge">{t('mediafiles.state.missingFile')}</span>
					{:else if c.gone}<span class="badge">{c.gone === 1 ? t('books.partsMissingOne') : t('books.partsMissingOther', { n: c.gone })}</span>{/if}
					{#each c.made as m (m)}<span class="badge">{m}</span>{/each}
				</p>
				{#if !page}
					<div class="skel"></div>
				{:else}
					{#if c.files.length}
						<dl class="tiles">
							<div><dt>{t(c.form === 'audiobook' ? 'books.length' : 'books.format')}</dt><dd>{(c.form === 'audiobook' ? c.length : c.types) || '—'}</dd></div>
							<div><dt>{t('discover.titleLibrary.size')}</dt><dd>{c.size}</dd></div>
							<div><dt>{t('discover.titleLibrary.added')}</dt><dd>{c.added}</dd></div>
						</dl>
					{:else}<p class="line" data-testid="copy-state">{c.none}</p>{/if}
					{#if c.readers}<p class="line" data-testid="book-readers"><bdi>{c.readers}</bdi>{#if !c.files.length && c.length}{' · '}{c.length}{/if}</p>{/if}
					{#if c.picked}<p class="line" data-testid="book-edition"><bdi>{c.picked}</bdi></p>{/if}
					{#each c.doubts as d (d.kind + (d.detail ?? ''))}
						<p class="doubt" data-testid="book-doubt" data-kind={d.kind}>{t(`importBooks.doubt.${d.kind}`)}{#if d.detail}{' '}<span>{serverWords(d.detail)}</span>{/if}</p>
					{/each}
					{#if c.files.length > 1}
						<details class="parts" data-testid="book-parts">
							<summary><Icon name="chevronRight" size={15} />{t(c.form === 'audiobook' ? 'books.parts' : 'books.files', { n: c.files.length })}</summary>
							<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
							<ol tabindex="0" aria-label={t('books.partsOf', { label: c.name })}>
								{#each c.files as f, i (f.id)}
									<li class:gone={f.state === 'missing'}><span class="n" aria-hidden="true">{i + 1}</span><span class="f" title={f.name}><bdi>{f.name ?? t('books.part', { n: f.part || i + 1 })}</bdi></span><span class="m">{[f.state === 'missing' ? t('books.partMissing') : '', bookLength(f.length_ms), bytes(f.size)].filter(Boolean).join(' · ')}</span></li>
								{/each}
							</ol>
						</details>
					{:else if c.files[0]?.name}<p class="file" title={c.files[0].name}><bdi>{c.files[0].name}</bdi></p>{/if}
					{#if c.save || (manage && c.slotId)}
						<p class="acts">
							{#if c.save}<PillButton small icon="download" href={c.save} download onclick={saveClick} data-testid="save-to-device">{t('discover.titleLibrary.saveToDevice')}</PillButton>{/if}
							{#if manage && c.slotId && onsearch}<PillButton small icon="search" disabled={busy === `b${c.slotId}`} onclick={() => onsearch(c.slotId, c.name)} data-testid="book-copy-search">{t('discover.titleOwned.searchNow')}</PillButton>{/if}
							{#if manage && c.slotId && onpick}<PillButton small icon="grid" onclick={() => onpick(c.slotId, c.name)} data-testid="book-copy-pick">{t('discover.titleLibrary.chooseARelease')}</PillButton>{/if}
						</p>
					{/if}
				{/if}
			</li>
		{/each}
	</ul>
{/if}

<style>
	.copies { display: grid; grid-template-columns: repeat(auto-fit, minmax(300px, 1fr)); align-items: start; gap: 12px; margin: 0; padding: 0; list-style: none; }
	.copy { display: grid; gap: 8px; align-content: start; min-width: 0; padding: 18px 20px; border-radius: var(--r-panel); background: var(--surface-1); box-shadow: 0 0 0 1px var(--line); }
	.copy p { margin: 0; }
	.top { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; font: 700 16px/1.2 var(--font-ui); }
	.top b { min-width: 0; margin-inline-end: 4px; font-weight: 700; overflow-wrap: anywhere; }
	.badge { display: inline-flex; align-items: center; border: 1px solid color-mix(in srgb, var(--text) 30%, transparent); color: var(--text-muted); height: var(--tag-h); padding: var(--tag-pad); border-radius: var(--tag-r); font: var(--tag-font); }
	.tiles { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; margin: 0; }
	.tiles > div { display: grid; gap: 2px; min-width: 0; padding: 9px 12px; border-radius: var(--r-btn); background: color-mix(in srgb, var(--text) 5%, transparent); }
	.tiles dt { color: var(--text-muted); font: 500 11.5px/1.2 var(--font-ui); }
	.tiles dd { margin: 0; font: 600 14px/1.3 var(--font-ui); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.line { color: var(--text-muted); font: 500 13px/1.4 var(--font-ui); overflow-wrap: anywhere; }
	.doubt { color: var(--wait-text); font: 500 13px/1.4 var(--font-ui); overflow-wrap: anywhere; }
	.doubt span { display: block; color: var(--text-muted); }
	.doubt:is([data-kind='part_missing'], [data-kind='order_unsure'], [data-kind='order_differs']) span::first-letter { text-transform: uppercase; }
	.file { padding-top: 10px; border-top: 1px solid color-mix(in srgb, var(--text) 8%, transparent); color: var(--text-muted); font: 500 12px/1.4 var(--font-mono, ui-monospace, monospace); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.parts { border-top: 1px solid color-mix(in srgb, var(--text) 8%, transparent); }
	summary { display: inline-flex; align-items: center; gap: 6px; min-height: 36px; padding-inline-end: 10px; border-radius: var(--r-btn); color: var(--text); font: 600 13px/1 var(--font-ui); cursor: pointer; list-style: none; }
	summary::-webkit-details-marker { display: none; }
	summary :global(svg) { transition: transform var(--dur-fast) var(--ease-out); }
	summary:dir(rtl) :global(svg) { transform: scaleX(-1); }
	[open] > summary :global(svg) { transform: rotate(90deg); }
	/* A long audiobook has hundreds of parts: the list scrolls in the card. */
	ol { max-height: 320px; margin: 0; padding: 0; overflow: auto; list-style: none; border-radius: var(--r-btn); }
	ol li { display: grid; grid-template-columns: 3ch minmax(0, 1fr) auto; align-items: baseline; gap: 10px; padding: 7px 4px; font: 500 13px/1.35 var(--font-ui); }
	ol li + li { border-top: 1px solid color-mix(in srgb, var(--text) 6%, transparent); }
	.n, .m { color: var(--text-muted); font-variant-numeric: tabular-nums; }
	.n { text-align: end; }
	.f { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.gone .f { color: var(--text-muted); text-decoration: line-through; }
	.acts { display: flex; flex-wrap: wrap; gap: 8px; }
	.skel { height: 66px; border-radius: var(--r-btn); background: var(--surface-2); animation: pulse 1.2s ease-in-out infinite alternate; }
	@keyframes pulse { to { opacity: .5; } }
	@media (max-width: 600px) { .copies { grid-template-columns: minmax(0, 1fr); } summary { min-height: 44px; } .f { display: -webkit-box; -webkit-line-clamp: 3; line-clamp: 3; -webkit-box-orient: vertical; white-space: normal; overflow-wrap: anywhere; } }
	@media (prefers-reduced-motion: reduce) { .skel { animation: none; } summary :global(svg) { transition: none; } }
</style>
