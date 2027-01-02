<script lang="ts" module>
	import type { AskBrief } from '../core/types.ts';
	import type { BookForm } from '../core/types-system.ts';

	export interface AskBook {
		id: string; // holyarrs:<id>
		name: string;
		year?: number | string;
		lengthMs?: number;
		owned?: BookForm[];
		asks?: Record<string, AskBrief>;
	}
</script>

<script lang="ts">
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Button from '#lib/ui/Button.svelte';
	import { bookLength } from '#lib/mediafiles/index.ts';
	import { api, message, ApiError } from '../core/api.ts';
	import type { Ask } from '../core/types.ts';

	let {
		onasked,
		onrefused
	}: {
		onasked: (book: AskBook, r: { ask: Ask; joined: boolean; already: boolean }) => void;
		onrefused?: (book: AskBook, body: Record<string, unknown>) => void;
	} = $props();

	let sheetOpen = $state(false);
	let picked = $state<AskBook | null>(null);
	let follow = $state(true);
	let chosen = $state<BookForm[]>([]);
	let sent: BookForm[] = [];
	let busy = $state(false);
	let error = $state('');

	const ownedSet = $derived(new Set<BookForm>(picked?.owned ?? []));
	const formDisabled = (f: BookForm) => ownedSet.has(f) || !!picked?.asks?.[f]?.mine;
	const formSub = (f: BookForm) => {
		if (ownedSet.has(f)) return t('books.ask.inLibrary');
		if (picked?.asks?.[f]?.mine) return t('books.ask.requested');
		if (f === 'audiobook' && picked?.lengthMs) return bookLength(picked.lengthMs);
		return '';
	};
	const bothOpen = $derived(!formDisabled('ebook') && !formDisabled('audiobook'));

	/** Shows the request sheet for one book. Preselects Ebook when available, else Audiobook. */
	export function open(b: AskBook) {
		picked = b;
		follow = true;
		sent = [];
		error = '';
		const owned = new Set<BookForm>(b.owned ?? []);
		const ebookOff = owned.has('ebook') || !!b.asks?.ebook?.mine;
		const audioOff = owned.has('audiobook') || !!b.asks?.audiobook?.mine;
		chosen = !ebookOff ? ['ebook'] : !audioOff ? ['audiobook'] : [];
		sheetOpen = true;
	}

	function toggle(f: BookForm) {
		if (formDisabled(f)) return;
		chosen = chosen.includes(f) ? chosen.filter((x) => x !== f) : [...chosen, f];
	}

	async function ask(e: SubmitEvent) {
		e.preventDefault();
		if (!picked || busy || !chosen.length) return;
		busy = true;
		error = '';
		const book = picked;
		const todo = chosen.filter((f) => !sent.includes(f));
		try {
			for (const format of todo) {
				const r = await api.post<{ ask: Ask; joined: boolean; already: boolean }>('/asks', {
					kind: 'book',
					id: book.id.includes(':') ? book.id : /^OL[1-9][0-9]*[WAM]$/.test(book.id) ? `openlibrary:${book.id}` : `holyarrs:${book.id}`,
					format,
					follow
				});
				sent.push(format);
				onasked(book, r);
			}
			sheetOpen = false;
		} catch (err) {
			error = message(err);
			if (err instanceof ApiError && err.status === 409) onrefused?.(book, err.body);
		} finally {
			busy = false;
		}
	}
</script>

<Sheet bind:open={sheetOpen} size="sm" title={picked ? t('requests.ask.title', { name: `${picked.name}${picked.year ? ` (${picked.year})` : ''}` }) : t('requests.ask.titleBare')}>
	{#if picked}
		<form id="ask-book-title" class="sheet-form" onsubmit={ask}>
			<p class="small muted">{t('requests.askMovie.hear')}</p>
			<fieldset class="forms">
				<legend class="label">{t('books.ask.getItAs')}</legend>
				{#if bothOpen}<p class="hint sub">{t('books.ask.pickMany')}</p>{/if}
				<div class="tiles">
					{#each (['ebook', 'audiobook'] as const) as f (f)}
						{@const off = formDisabled(f)}
						{@const on = chosen.includes(f)}
						{@const sub = formSub(f)}
						<button
							type="button"
							class="tile"
							class:on
							class:off
							disabled={off}
							aria-pressed={on}
							data-testid={`ask-book-${f}`}
							onclick={() => toggle(f)}
						>
							<span class="t-name">{t(`books.form.${f}`)}</span>
							{#if sub}<span class="t-sub">{sub}</span>{/if}
						</button>
					{/each}
				</div>
			</fieldset>
			<label class="checkline" data-testid="follow-box">
				<input type="checkbox" bind:checked={follow} />
				<span><b>{t('requests.add.follow')}</b><br /><span class="hint">{t('requests.add.followHint')}</span></span>
			</label>
			{#if error}<p class="form-error" role="alert">{error}</p>{/if}
		</form>
	{/if}
	{#snippet footer()}
		<Button variant="plain" onclick={() => (sheetOpen = false)}>{t('requests.add.cancel')}</Button>
		<Button variant="primary" type="submit" form="ask-book-title" {busy} disabled={!chosen.length} data-testid="ask-book-submit">
			{picked ? t('requests.ask.title', { name: picked.name }) : t('requests.ask.bare')}
		</Button>
	{/snippet}
</Sheet>

<style>
	.sheet-form { display: flex; flex-direction: column; gap: 10px; }
	.forms { border: 0; padding: 0; margin: 4px 0 0; }
	.label { font: 600 14px/1.35 var(--font-ui); color: var(--text); padding: 0; }
	.sub { margin: 2px 0 8px; }
	.tiles { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; margin-top: 8px; }
	.tile {
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: 2px;
		min-height: 54px;
		padding: 10px 14px;
		border: 1px solid var(--line-strong);
		border-radius: var(--r-btn);
		background: var(--surface-2);
		color: var(--text);
		font: 600 14px/1.3 var(--font-ui);
		cursor: pointer;
		text-align: center;
	}
	.tile.on {
		background: var(--text);
		color: var(--bg);
		border-color: var(--text);
	}
	.tile.off {
		opacity: 0.55;
		cursor: default;
	}
	.t-sub { font: 400 12px/1.3 var(--font-ui); opacity: 0.8; }
	.form-error { margin: 4px 0 0; color: var(--fail); font: var(--t-callout); }
</style>
