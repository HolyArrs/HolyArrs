<!-- Build with AI, Import and Share for themes. Build with AI copies a one-line prompt; Import takes a file, a share code or pasted JSON and runs the usual check; Share gives a code and a .json download. -->
<script lang="ts">
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { plainMessage as message } from '#lib/core/settings.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import { AI_THEME_PROMPT } from './ai-theme-prompt.ts';
	import { downloadTheme, readShared, toShareCode } from './theme-share.ts';
	import { keepOwnTheme, switchTheme } from './theme.svelte.ts';
	import { parseColour, type Nudge, type ThemeFile } from './theme-file.ts';

	let { show = $bindable(''), sharing = null }: { show?: '' | 'ai' | 'import' | 'share'; sharing?: ThemeFile | null } = $props();

	let copied = $state<Record<string, '' | 'ok' | 'fail'>>({});
	let promptBox = $state<HTMLElement | null>(null);
	let codeBox = $state<HTMLTextAreaElement | null>(null);
	let pasted = $state('');
	let problem = $state('');
	let nudged = $state<Nudge[]>([]);
	let busy = $state(false);
	let code = $state('');

	const closer = (o: boolean) => {
		if (!o) show = '';
	};
	// A nudge names what was sent; only a colour the check can read is drawn, so nothing else reaches a style.
	const swatch = (c: string) => (parseColour(c) ? c : 'transparent');

	$effect(() => {
		if (show === 'ai') void copy('prompt', AI_THEME_PROMPT, promptBox);
		if (show === 'import') {
			pasted = '';
			problem = '';
			nudged = [];
		}
		if (show === 'share' && sharing) {
			code = '';
			void toShareCode(sharing).then((c) => (code = c));
		}
	});

	async function copy(key: string, text: string, el?: HTMLElement | null) {
		try {
			await navigator.clipboard.writeText(text);
			copied[key] = 'ok';
			setTimeout(() => (copied[key] = ''), 2000);
		} catch {
			copied[key] = 'fail';
			if (el instanceof HTMLTextAreaElement) {
				el.focus();
				el.select();
			} else if (el) {
				const r = document.createRange();
				r.selectNodeContents(el);
				getSelection()?.removeAllRanges();
				getSelection()?.addRange(r);
			}
		}
	}

	async function fromFile(e: Event) {
		const f = (e.currentTarget as HTMLInputElement).files?.[0];
		if (!f) return;
		// Read no more than a theme may be, so a huge file never fills the memory.
		pasted = f.size > 8192 ? 'x'.repeat(8193) : await f.text();
		await take();
	}

	async function take() {
		problem = '';
		nudged = [];
		const c = await readShared(pasted);
		if (!c.ok) {
			problem = c.error === 'too big' ? t('accounts.theme.importTooBig') : t('accounts.theme.importBad');
			return;
		}
		nudged = c.nudged;
		busy = true;
		try {
			const r = await keepOwnTheme(c.theme);
			switchTheme({ id: r.theme.id, mine: r.id, file: r.theme });
			toasts.push(t('accounts.theme.imported', { name: r.theme.name }), 'ok', { body: nudged.length ? t('accounts.theme.nudged') : undefined });
			if (!nudged.length) show = '';
		} catch (e) {
			problem = message(e);
		} finally {
			busy = false;
		}
	}
</script>

{#snippet copyBtn(key: string, text: string, target: () => HTMLElement | null)}
	<button type="button" class="cbtn" onclick={() => copy(key, text, target())} data-testid="theme-copy-{key}">
		<Icon name={copied[key] === 'ok' ? 'check' : 'copy'} size={14} /><span>{copied[key] === 'ok' ? t('accounts.theme.copied') : t('accounts.theme.copy')}</span>
	</button>
{/snippet}

<Sheet bind:open={() => show === 'ai', closer} size="md" title={t('accounts.theme.buildAi')}>
	<div class="sheet" data-testid="theme-ai-sheet">
		<p class="muted">{t('accounts.theme.buildAiBody')}</p>
		<div class="phead">
			<span class="status" role="status">
				{#if copied.prompt === 'ok'}<Icon name="check" size={14} />{t('accounts.theme.promptCopied')}{:else if copied.prompt === 'fail'}{t('accounts.theme.copyFailed')}{/if}
			</span>
			{@render copyBtn('prompt', AI_THEME_PROMPT, () => promptBox)}
		</div>
		<code class="box" dir="ltr" bind:this={promptBox} data-testid="theme-ai-prompt">{AI_THEME_PROMPT}</code>
		<div><Button variant="secondary" icon="upload" onclick={() => (show = 'import')}>{t('accounts.theme.importTitle')}</Button></div>
	</div>
</Sheet>

<Sheet bind:open={() => show === 'import', closer} size="md" title={t('accounts.theme.importTitle')}>
	<div class="sheet" data-testid="theme-import-sheet">
		<p class="muted">{t('accounts.theme.importBody')}</p>
		<label class="file">
			<Icon name="upload" size={16} /><span>{t('accounts.theme.importFile')}</span>
			<input type="file" accept=".json,application/json" onchange={fromFile} data-testid="theme-import-file" />
		</label>
		<label class="paste">
			<span>{t('accounts.theme.importPaste')}</span>
			<textarea rows="5" dir="ltr" spellcheck="false" bind:value={pasted} placeholder="ha-theme:…" data-testid="theme-import-text"></textarea>
		</label>
		{#if problem}<p class="bad" role="alert">{problem}</p>{/if}
		{#if nudged.length}
			<div class="nudges" role="status" data-testid="theme-import-nudges">
				<p>{t('accounts.theme.nudged')}</p>
				<ul>{#each nudged as n (n.mode + n.key)}<li dir="ltr"><span class="chip" style:background={swatch(n.from)}></span>{t('accounts.theme.c.' + n.key)} ({t(n.mode === 'light' ? 'accounts.theme.light' : 'accounts.theme.dark')}) <span class="chip" style:background={swatch(n.to)}></span></li>{/each}</ul>
			</div>
		{/if}
		<div><Button variant="primary" {busy} disabled={busy || !pasted.trim()} onclick={take} data-testid="theme-import-go">{t('accounts.theme.importGo')}</Button></div>
	</div>
</Sheet>

<Sheet bind:open={() => show === 'share', closer} size="md" title={t('accounts.theme.shareTitle', { name: sharing?.name ?? '' })}>
	<div class="sheet" data-testid="theme-share-sheet">
		<p class="muted">{t('accounts.theme.shareBody')}</p>
		<div class="phead">
			<b>{t('accounts.theme.shareCode')}</b>
			{@render copyBtn('code', code, () => codeBox)}
		</div>
		<textarea class="box" rows="4" dir="ltr" readonly value={code} bind:this={codeBox} data-testid="theme-share-code"></textarea>
		{#if sharing}<div><Button variant="secondary" icon="download" onclick={() => sharing && downloadTheme(sharing)}>{t('accounts.theme.download')}</Button></div>{/if}
	</div>
</Sheet>

<style>
	.sheet { display: grid; gap: 12px; min-width: 0; }
	.sheet p { margin: 0; }
	.muted { color: var(--text-muted); font: var(--t-callout); }
	.phead { display: flex; align-items: center; justify-content: space-between; gap: 8px; min-height: 32px; }
	.status { display: inline-flex; align-items: center; gap: 4px; color: var(--ok-text); font: 600 13px/1.3 var(--font-ui); }
	.box { display: block; box-sizing: border-box; width: 100%; padding: 10px 12px; overflow-wrap: anywhere; user-select: all; resize: none; border: 0; border-radius: var(--r-btn); box-shadow: inset 0 0 0 1px var(--line-strong); background: var(--surface-2); color: var(--text); font: 12px/1.5 var(--font-mono); }
	.cbtn { flex: none; display: inline-flex; align-items: center; gap: 5px; height: 30px; padding: 0 12px; border: 0; border-radius: var(--r-pill); background: var(--surface-1); box-shadow: 0 0 0 1px var(--line-strong); color: var(--text); font: 600 12px/1 var(--font-ui); cursor: pointer; }
	.cbtn:hover { background: var(--surface-2); }
	.cbtn:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
	.file { position: relative; display: inline-flex; align-items: center; justify-self: start; gap: 6px; height: 36px; padding: 0 14px; border-radius: var(--r-btn); background: var(--surface-2); box-shadow: inset 0 0 0 1px var(--line-strong); font: 600 14px/1 var(--font-ui); cursor: pointer; }
	.file:focus-within { outline: 2px solid var(--accent); outline-offset: 2px; }
	.file input { position: absolute; inset: 0; opacity: 0; cursor: pointer; }
	.paste { display: grid; gap: 4px; font: var(--t-subhead); }
	.paste textarea { box-sizing: border-box; width: 100%; padding: 10px 12px; border: 0; border-radius: var(--r-btn); box-shadow: inset 0 0 0 1px var(--line-strong); background: var(--surface-2); color: var(--text); font: 12px/1.5 var(--font-mono); resize: vertical; }
	.bad { color: var(--fail-text); font: var(--t-subhead); }
	.nudges { display: grid; gap: 6px; padding: 10px 12px; border-radius: var(--r-btn); background: color-mix(in srgb, var(--wait) 12%, transparent); font: var(--t-subhead); }
	.nudges ul { display: grid; gap: 4px; margin: 0; padding: 0; list-style: none; }
	.nudges li { display: flex; align-items: center; gap: 6px; }
	.chip { width: 14px; height: 14px; border-radius: 50%; box-shadow: inset 0 0 0 1px var(--line-strong); }
</style>
