<!-- Customize: a copy of the theme in use, changed live on the page. A side panel on wide screens and a bottom sheet at 60% height on phones, so the page above stays visible as the preview. It is not modal on purpose: the page is the preview. -->
<script lang="ts">
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { plainMessage as message } from '#lib/core/settings.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import SegmentedControl from '#lib/ui/SegmentedControl.svelte';
	import ThemeCards from './ThemeCards.svelte';
	import { ask } from '#lib/ui/ask.svelte.ts';
	import { untrack } from 'svelte';
	import { checkTheme, contrast, formatColour, parseColour, SCHEMA, type Mode, type ThemeFile } from './theme-file.ts';
	import { themeModes } from './theme-apply.ts';
	import { activeTheme, dropOwnTheme, keepOwnTheme, previewTheme, switchTheme, theme } from './theme.svelte.ts';

	let { open = $bindable(false) }: { open?: boolean } = $props();

	// Status colours are read as text too, so they get a badge like the text colours.
	const READ = new Set([...SCHEMA.mustRead, 'text-faint', 'ok', 'wait', 'fail', 'info']);
	let base = $state<ThemeFile>(activeTheme());
	let mine = $state(0);
	let draft = $state<ThemeFile>(copyOf(activeTheme(), 0));
	let editMode = $state<Mode>('light');
	let busy = $state(false);
	let panel = $state<HTMLElement | null>(null);

	const modes = $derived(themeModes(draft));
	// The small preview shows only the mode being edited; the page itself stays in the mode in use.
	const shownDraft = $derived.by(() => {
		const d = $state.snapshot(draft) as ThemeFile;
		return { ...d, light: editMode === 'light' ? d.light : undefined, dark: editMode === 'dark' ? d.dark : undefined };
	});
	const modeTabs = $derived(modes.map((m) => ({ value: m, label: t(m === 'light' ? 'accounts.theme.light' : 'accounts.theme.dark') })));

	// Opening takes a fresh copy of the theme in use; closing puts the picked theme back on the page.
	$effect(() => {
		if (!open) return;
		untrack(() => {
			base = activeTheme();
			mine = theme.mine;
			draft = copyOf(base, mine);
			editMode = draft[theme.value] ? theme.value : themeModes(draft)[0];
		});
		queueMicrotask(() => panel?.querySelector<HTMLElement>('input')?.focus());
		return () => previewTheme(null);
	});
	$effect(() => {
		if (open) previewTheme($state.snapshot(draft) as ThemeFile);
	});

	function copyOf(f: ThemeFile, own: number): ThemeFile {
		const c = structuredClone($state.snapshot(f)) as ThemeFile;
		if (!own) {
			const slug = c.name.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '').slice(0, 28) || 'theme';
			c.id = `${slug}-${Math.random().toString(36).slice(2, 8)}`;
			c.name = `${c.name} 2`.slice(0, SCHEMA.nameMax);
			c.author = '';
		}
		return c;
	}

	// <input type=color> takes #rrggbb only; a see-through colour keeps its alpha.
	function hexOf(v: string): string {
		const c = parseColour(v);
		return c ? formatColour([c[0], c[1], c[2], 1]) : '#000000';
	}
	function setColour(key: string, hex: string) {
		const old = parseColour(draft[editMode]![key]);
		const c = parseColour(hex);
		if (!c) return;
		draft[editMode]![key] = formatColour([c[0], c[1], c[2], old?.[3] ?? 1]);
	}
	function ratio(key: string): number {
		const p = draft[editMode]!;
		const fg = parseColour(p[key]), bg = parseColour(p.bg);
		return fg && bg ? Math.round(contrast(fg, bg) * 10) / 10 : 0;
	}

	function reset() {
		draft = copyOf(base, mine);
	}
	async function save() {
		const c = checkTheme($state.snapshot(draft));
		if (!c.ok) {
			toasts.push(t('accounts.theme.couldntSave'), 'fail', { body: c.error });
			return;
		}
		busy = true;
		try {
			const r = await keepOwnTheme(c.theme, mine);
			previewTheme(null);
			switchTheme({ id: r.theme.id, mine: r.id, file: r.theme });
			toasts.push(t('accounts.theme.saved', { name: r.theme.name }), 'ok', { body: c.nudged.length ? t('accounts.theme.nudged') : undefined });
			open = false;
		} catch (e) {
			toasts.push(t('accounts.theme.couldntSave'), 'fail', { body: message(e) });
		} finally {
			busy = false;
		}
	}
	async function remove() {
		if (!mine || !(await ask(t('accounts.theme.deleteAsk', { name: base.name }), { yes: t('accounts.theme.delete'), danger: true }))) return;
		busy = true;
		try {
			await dropOwnTheme(mine);
			toasts.push(t('accounts.theme.deleted'), 'ok');
			open = false;
		} catch (e) {
			toasts.push(t('accounts.theme.couldntSave'), 'fail', { body: message(e) });
		} finally {
			busy = false;
		}
	}
	function keys(e: KeyboardEvent) {
		if (e.key === 'Escape') {
			e.stopPropagation();
			open = false;
		}
	}
</script>

{#if open}
	<div class="editor" role="dialog" tabindex="-1" aria-modal="false" aria-labelledby="th-ed-t" bind:this={panel} onkeydown={keys} data-testid="theme-editor">
		<header>
			<h2 id="th-ed-t">{t('accounts.theme.editorTitle')}</h2>
			<IconButton icon="x" label={t('accounts.theme.close')} onclick={() => (open = false)} />
		</header>
		<div class="scroll">
			<label class="field">
				<span>{t('accounts.theme.name')}</span>
				<input type="text" maxlength={SCHEMA.nameMax} bind:value={draft.name} data-testid="theme-editor-name" />
			</label>

			<section aria-labelledby="th-ed-c">
				<h3 id="th-ed-c">{t('accounts.theme.colours')}</h3>
				{#if modes.length > 1}<SegmentedControl label={t('accounts.theme.colours')} options={modeTabs} bind:value={editMode} size="sm" />{/if}
				<div class="preview" data-testid="theme-editor-preview" data-mode={editMode}><ThemeCards themes={[{ key: 'draft', file: shownDraft }]} selected="draft" onpick={() => {}} label={t('accounts.theme.editorTitle')} /></div>
				<ul class="colours">
					{#each SCHEMA.palette as key (key)}
						{@const r = READ.has(key) ? ratio(key) : 0}
						<li>
							<label class="col">
								<input type="color" value={hexOf(draft[editMode]?.[key] ?? '#000000')} oninput={(e) => setColour(key, e.currentTarget.value)} data-testid="theme-editor-{key}" />
								<span class="cname">{t('accounts.theme.c.' + key)}</span>
							</label>
							{#if r}<span class="badge" class:low={r < SCHEMA.minContrast} title={r < SCHEMA.minContrast ? t('accounts.theme.contrastLow') : t('accounts.theme.contrastOk')}>{r}:1</span>{/if}
						</li>
					{/each}
				</ul>
				<p class="hint">{t('accounts.theme.contrastHint')}</p>
			</section>

			<section aria-labelledby="th-ed-ty">
				<h3 id="th-ed-ty">{t('accounts.theme.type')}</h3>
				<div class="line">
					<span>{t('accounts.theme.font')}</span>
					<SegmentedControl label={t('accounts.theme.font')} size="sm" options={[{ value: 'geist', label: 'Geist' }, { value: 'anton', label: 'Anton' }, { value: 'system', label: t('accounts.theme.system') }]} bind:value={draft.type.display} />
				</div>
				<label class="switch"><input type="checkbox" bind:checked={draft.type.uppercase} /><span class="sw" aria-hidden="true"></span><span>{t('accounts.theme.uppercase')}</span></label>
			</section>

			<section aria-labelledby="th-ed-sh">
				<h3 id="th-ed-sh">{t('accounts.theme.shape')}</h3>
				<label class="line">
					<span>{t('accounts.theme.radius')}</span>
					<input type="range" min={SCHEMA.shape.radius[0]} max={SCHEMA.shape.radius[1]} step="1" bind:value={draft.shape.radius} data-testid="theme-editor-radius" />
					<output>{draft.shape.radius}px</output>
				</label>
				<div class="line">
					<span>{t('accounts.theme.shadow')}</span>
					<SegmentedControl label={t('accounts.theme.shadow')} size="sm" options={[{ value: 'soft', label: t('accounts.theme.shadowSoft') }, { value: 'none', label: t('accounts.theme.none') }, { value: 'hard', label: t('accounts.theme.shadowHard') }]} bind:value={draft.shape.shadow} />
				</div>
				<label class="switch"><input type="checkbox" checked={draft.shape.border > 1} onchange={(e) => (draft.shape.border = e.currentTarget.checked ? 2 : 1)} /><span class="sw" aria-hidden="true"></span><span>{t('accounts.theme.thickEdges')}</span></label>
			</section>

			<section aria-labelledby="th-ed-ef">
				<h3 id="th-ed-ef">{t('accounts.theme.effects')}</h3>
				<label class="switch"><input type="checkbox" bind:checked={draft.effects.glass} /><span class="sw" aria-hidden="true"></span><span>{t('accounts.theme.glass')}</span></label>
				<label class="switch"><input type="checkbox" bind:checked={draft.effects.glow} /><span class="sw" aria-hidden="true"></span><span>{t('accounts.theme.glow')}</span></label>
				<div class="line">
					<span>{t('accounts.theme.pattern')}</span>
					<SegmentedControl label={t('accounts.theme.pattern')} size="sm" options={[{ value: 'none', label: t('accounts.theme.none') }, { value: 'grid', label: t('accounts.theme.patternGrid') }, { value: 'dots', label: t('accounts.theme.patternDots') }]} bind:value={draft.effects.pattern} />
				</div>
			</section>
		</div>
		<footer>
			{#if mine}<Button variant="destructive" disabled={busy} onclick={remove}>{t('accounts.theme.delete')}</Button>{/if}
			<Button variant="secondary" disabled={busy} onclick={reset}>{t('accounts.theme.reset')}</Button>
			<Button variant="primary" {busy} disabled={busy} onclick={save} data-testid="theme-editor-save">{t('accounts.theme.save')}</Button>
		</footer>
	</div>
{/if}

<style>
	.editor { position: fixed; z-index: 60; inset-block: 12px; inset-inline-end: 12px; display: flex; flex-direction: column; width: min(380px, calc(100vw - 24px)); border-radius: var(--r-panel); background: var(--surface-1); box-shadow: var(--shadow-modal), 0 0 0 1px var(--line); color: var(--text); }
	@media (max-width: 767px) {
		.editor { inset: auto 0 0 0; width: 100%; height: 60dvh; border-radius: var(--r-modal) var(--r-modal) 0 0; padding-bottom: env(safe-area-inset-bottom); }
	}
	header { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding-block: 12px 8px; padding-inline: 16px 12px; }
	h2 { margin: 0; font: var(--t-headline); }
	.scroll { flex: 1; display: grid; align-content: start; gap: 18px; padding: 4px 16px 16px; overflow: auto; overscroll-behavior: contain; }
	section { display: grid; gap: 8px; }
	h3 { margin: 0; color: var(--text-muted); font: 600 11px/1.2 var(--font-ui); letter-spacing: .08em; text-transform: uppercase; }
	.field { display: grid; gap: 4px; font: var(--t-subhead); }
	.field input { height: 38px; padding: 0 10px; border: 0; border-radius: var(--r-btn); background: var(--surface-2); box-shadow: inset 0 0 0 1px var(--line-strong); color: var(--text); font: var(--t-body); }
	.preview { max-width: 220px; }
	.colours { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 6px 10px; margin: 0; padding: 0; list-style: none; }
	.colours li { display: flex; align-items: center; justify-content: space-between; gap: 6px; min-width: 0; }
	.col { display: flex; align-items: center; gap: 8px; min-width: 0; cursor: pointer; }
	.col input { flex: none; width: 28px; height: 28px; padding: 0; border: 0; border-radius: 50%; background: none; cursor: pointer; }
	.col input::-webkit-color-swatch-wrapper { padding: 0; }
	.col input::-webkit-color-swatch { border: 0; border-radius: 50%; box-shadow: inset 0 0 0 1px var(--line-strong); }
	.cname { overflow: hidden; font: var(--t-subhead); text-overflow: ellipsis; white-space: nowrap; }
	.badge { flex: none; padding: 1px 6px; border-radius: var(--r-pill); background: color-mix(in srgb, var(--ok) 14%, transparent); color: var(--ok-text); font: 600 11px/1.5 var(--font-ui); font-variant-numeric: tabular-nums; }
	.badge.low { background: color-mix(in srgb, var(--fail) 14%, transparent); color: var(--fail-text); }
	.hint { margin: 0; color: var(--text-muted); font: var(--t-footnote); }
	.line { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px; font: var(--t-subhead); }
	.line input[type='range'] { flex: 1; min-width: 120px; accent-color: var(--accent); }
	output { min-width: 3.5ch; color: var(--text-muted); font-variant-numeric: tabular-nums; text-align: end; }
	footer { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 8px; padding: 12px 16px; box-shadow: inset 0 1px 0 var(--line); }
</style>
