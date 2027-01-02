<!-- The ebook and the audiobook a scan found of one book: which come in, as which edition, and what the match rests on. -->
<script lang="ts">
	import { editionText, editionsOf, evidenceText, lengthText, partsText, type BookEdition, type BookEvidence, type BookForm, type FormPicks } from './import-books.ts';
	import { canAdopt, matchKey, type AdoptCandidate } from './organise.ts';
	import { message } from '../core/api.ts';
	import { bytes } from '../core/format.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { serverWords } from '#lib/core/i18n/server-words.ts';

	let { f, id, picks = $bindable() }: { f: AdoptCandidate; /** The book picked for the folder. */ id?: string; picks?: FormPicks } = $props();

	const AUTO = '\u0000auto';
	const book = $derived(f.book);
	const open = $derived(canAdopt(f));
	/** The book the scan matched is still the one picked, so what it compared holds. */
	const asFound = $derived(!!f.match && id === matchKey(f.match));
	let other = $state<{ id: string; editions: BookEdition[]; error?: string } | null>(null);
	const editions = $derived(asFound ? (book?.editions ?? []) : other?.id === id ? (other?.editions ?? []) : []);

	// Another book was picked by hand: its editions are asked for, and an edition of the one before goes.
	$effect(() => {
		if (!id || asFound || !open || other?.id === id) return;
		const want = id;
		editionsOf(want).then(
			(editions) => want === id && (other = { id: want, editions }),
			(e) => want === id && (other = { id: want, editions: [], error: message(e) })
		);
	});
	let was: string | undefined;
	$effect(() => {
		if (was !== undefined && was !== id && picks) picks = Object.fromEntries(Object.entries(picks).map(([k, p]) => [k, { leave: p.leave }]));
		was = id;
	});

	function set(form: BookForm, change: { leave?: boolean; edition?: string }) {
		picks = { ...picks, [form.key]: { ...picks?.[form.key], ...change } };
	}

	const autoLabel = (form: BookForm) => {
		const e = asFound ? book?.editions.find((x) => x.id === form.edition) : undefined;
		return e ? editionText(e) : t(asFound ? 'importBooks.anyEdition' : 'importBooks.byFiles');
	};
	const facts = (form: BookForm) =>
		[partsText(form), form.types.join(', '), bytes(form.size), lengthText(form.length_ms), form.narrators?.length ? t('importBooks.readBy', { names: form.narrators.join(', ') }) : ''].filter(Boolean).join(' · ');
	const whyHere = $derived(f.status === 'matched' || f.status === 'in_library' ? '' : serverWords(f.why));
</script>

{#snippet compared(list: BookEvidence[], head: string)}
	{#if list.length}
		<table>
			<caption>{head}</caption>
			<thead><tr><th scope="col"><span class="sr-only">{t('importBooks.fact')}</span></th><th scope="col">{t('importBooks.files')}</th><th scope="col">{t('importBooks.book')}</th><th scope="col"><span class="sr-only">{t('importBooks.result')}</span></th></tr></thead>
			<tbody>
				{#each list as e (e.what)}
					<tr class={e.result} data-testid="book-evidence" data-what={e.what} data-result={e.result}>
						<th scope="row">{t(`importBooks.what.${e.what}`)}</th>
						<td>{evidenceText(e.what, e.files)}</td>
						<td>{evidenceText(e.what, e.book)}</td>
						<td class="res">{t(`importBooks.result.${e.result}`)}</td>
					</tr>
				{/each}
			</tbody>
		</table>
	{/if}
{/snippet}

{#if book}
	<div class="bf" data-testid="book-forms">
		{#if whyHere && open}<p class="why" data-testid="book-why">{whyHere}</p>{/if}
		{#each book.forms as form (form.key)}
			<div class="form" data-testid="book-form" data-format={form.format}>
				{#if open && !form.in_library && book.forms.length > 1}
					<label class="line"><input type="checkbox" checked={!picks?.[form.key]?.leave} onchange={(e) => set(form, { leave: !e.currentTarget.checked })} /><b>{t(`importBooks.form.${form.format}`)}</b></label>
				{:else}
					<b class="line">{t(`importBooks.form.${form.format}`)}</b>
				{/if}
				<span class="facts">{facts(form)}</span>
				{#if form.in_library}
					<span class="facts">{t('importBooks.inLibrary')}</span>
				{:else if open && id}
					<label class="ed"><span class="facts">{t('importBooks.edition')}</span>
						<select class="input" value={picks?.[form.key]?.edition ?? AUTO} disabled={picks?.[form.key]?.leave} onchange={(e) => set(form, { edition: e.currentTarget.value === AUTO ? undefined : e.currentTarget.value })} data-testid="book-edition">
							<option value={AUTO}>{autoLabel(form)}</option>
							{#if !asFound || form.edition}<option value="">{t('importBooks.anyEdition')}</option>{/if}
							{#each editions.filter((e) => e.format === form.format && !(asFound && e.id === form.edition)) as e (e.id)}<option value={e.id}>{editionText(e)}</option>{/each}
						</select>
					</label>
				{/if}
				{#each form.doubts as d (d.kind)}
					<p class="doubt" data-testid="book-doubt" data-kind={d.kind}>{t(`importBooks.doubt.${d.kind}`)}{#if d.detail}<span class="facts detail">{serverWords(d.detail)}</span>{/if}</p>
				{/each}
				{#if asFound && form.why && serverWords(form.why) !== whyHere}<p class="doubt">{serverWords(form.why)}</p>{/if}
			</div>
		{/each}
		{#if other?.error && !asFound}<p class="doubt" role="alert">{t('importBooks.noEditions', { why: other.error })}</p>{/if}
		{#if book.refused.length}
			<ul class="doubt list" data-testid="book-refused">{#each book.refused as r (r.path)}<li><span class="path">{r.path}</span> {serverWords(r.detail) || t(`importBooks.refused.${r.why}`)}</li>{/each}</ul>
		{/if}
		{#if book.extras.length}<p class="facts" data-testid="book-extras">{t('importBooks.along', { files: book.extras.map((x) => x.path.slice(x.path.lastIndexOf('/') + 1)).join(', ') })}</p>{/if}
		{#if asFound && (book.evidence.length || book.forms.some((x) => x.evidence.length))}
			<details data-testid="book-compare">
				<summary>{t('importBooks.compare')}</summary>
				{@render compared(book.evidence, t('importBooks.theBook'))}
				{#each book.forms as form (form.key)}{@render compared(form.evidence, t(`importBooks.form.${form.format}`))}{/each}
			</details>
		{/if}
		{#if f.videos.length > 1}
			<details data-testid="book-files">
				<summary>{t('importBooks.showFiles')}</summary>
				<ol class="list">{#each f.videos as v (v.path)}<li class="path">{v.path.startsWith(`${f.folder}/`) ? v.path.slice(f.folder.length + 1) : v.path}</li>{/each}</ol>
				{#if f.cut}<p class="facts">{t('importBooks.moreFiles')}</p>{/if}
			</details>
		{/if}
	</div>
{/if}

<style>
	.bf { display: grid; gap: 8px; min-width: 0; font: var(--t-footnote); }
	.bf p { margin: 0; }
	.why { color: var(--text); }
	.form { display: grid; gap: 4px; min-width: 0; }
	.line { display: flex; align-items: center; gap: 8px; font-weight: 600; }
	.line input { width: 18px; height: 18px; margin: 0; accent-color: var(--accent); }
	.facts { color: var(--text-muted); overflow-wrap: anywhere; }
	.ed { display: grid; gap: 4px; max-width: 420px; min-width: 0; }
	.ed select { width: 100%; min-width: 0; min-height: 36px; font-size: 13px; text-overflow: ellipsis; }
	.doubt { color: var(--wait-text); overflow-wrap: anywhere; }
	.detail { display: block; }
	.doubt:is([data-kind='part_missing'], [data-kind='order_unsure'], [data-kind='order_differs']) .detail::first-letter { text-transform: uppercase; }
	.list { display: grid; gap: 2px; margin: 0; padding-inline-start: 20px; }
	.path { overflow-wrap: anywhere; }
	summary { padding-block: 6px; color: var(--text-muted); cursor: pointer; }
	summary:hover { color: var(--text); }
	summary:focus-visible { outline: none; box-shadow: var(--focus-ring); border-radius: var(--r-sm); }
	table { width: 100%; max-width: 620px; margin-bottom: 8px; border-collapse: collapse; table-layout: fixed; }
	caption { padding-block: 4px; font-weight: 600; text-align: start; }
	th, td { padding: 4px 8px; padding-inline-start: 0; border-top: 1px solid var(--line); text-align: start; vertical-align: top; overflow-wrap: anywhere; font-weight: 400; }
	thead th, tbody th { color: var(--text-muted); }
	.differs .res { color: var(--fail-text); font-weight: 600; }
	.fits .res { color: var(--ok-text); font-weight: 600; }
	/* A phone gives each fact two lines: its name, then both sides and the result. */
	@media (max-width: 600px) {
		tr { display: grid; grid-template-columns: 1fr 1fr auto; border-top: 1px solid var(--line); }
		th, td { border-top: 0; }
		tr > th:first-child { grid-column: 1 / -1; padding-bottom: 0; }
	}
	@media (pointer: coarse) {
		.line, .ed select { min-height: 44px; }
		summary { padding-block: 14px; }
	}
</style>
