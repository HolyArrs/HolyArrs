<!-- Customize: a copy of the theme in use, changed live on the page. A side panel on wide screens and a bottom sheet at 60% height on phones, so the page above stays visible as the preview. It is not modal on purpose: the page is the preview. -->
<script lang="ts">
	import BrandMark from '#lib/ui/BrandMark.svelte';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { plainMessage as message } from '#lib/core/settings.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import SegmentedControl from '#lib/ui/SegmentedControl.svelte';
	import ThemeCards from './ThemeCards.svelte';
	import { ask } from '#lib/ui/ask.svelte.ts';
	import { untrack } from 'svelte';
	import { BUILT_IN, checkTheme, contrast, formatColour, parseColour, SCHEMA, type Mode, type ThemeFile } from './theme-file.ts';
	import { themeModes } from './theme-apply.ts';
	import { fishCount } from './particles-aquarium.ts';
	import { rainLevel } from './particles-citynight.ts';
	import { snowLevel } from './snow.ts';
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
	// Widest swatch row (swatch, one-line name, badge), so the lists drop to fewer columns instead of wrapping a name.
	let colW = $state(0);
	let logoW = $state(0);
	$effect(() => {
		if (!open || !panel) return;
		void t('accounts.theme.c.page');
		const measure = () => {
			let w = 0, lw = 0;
			for (const li of panel!.querySelectorAll<HTMLElement>('.colours li')) {
				const name = li.querySelector<HTMLElement>('.cname'), badge = li.querySelector<HTMLElement>('.badge');
				const need = 36 + (name?.scrollWidth ?? 0) + (badge ? badge.offsetWidth + 8 : 0);
				if (li.closest('.logo-row')) lw = Math.max(lw, need);
				else w = Math.max(w, need);
			}
			colW = Math.ceil(w);
			logoW = Math.ceil(lw);
		};
		measure();
		document.fonts?.ready.then(measure);
	});

	const LOADER = ['logo-ring', 'logo-track'];
	const LOGO = SCHEMA.palette.filter((k) => k.startsWith('logo-') && !LOADER.includes(k));
	const modes = $derived(themeModes(draft));
	const logoVars = $derived(SCHEMA.palette.filter((k) => k.startsWith('logo-')).map((k) => `--${k}: ${draft[editMode]?.[k] ?? (BUILT_IN[0][editMode] as Record<string, string>)?.[k]}`).join(';'));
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
	// The panel lives on <body> so a page's own layers (the sticky top bar) can never sit over its header.
	function toBody(node: HTMLElement) {
		document.body.appendChild(node);
		return { destroy: () => node.remove() };
	}
	function keys(e: KeyboardEvent) {
		if (e.key === 'Escape') {
			e.stopPropagation();
			open = false;
		}
	}
</script>

{#if open}
	<div class="editor" role="dialog" tabindex="-1" aria-modal="false" aria-labelledby="th-ed-t" bind:this={panel} use:toBody onkeydown={keys} data-testid="theme-editor">
		<header>
			<h2 id="th-ed-t">{t('accounts.theme.editorTitle')}</h2>
			<IconButton icon="x" label={t('accounts.theme.close')} onclick={() => (open = false)} />
		</header>
		<div class="scroll" style:--colw="{colW || 150}px" style:--logow="{logoW || 110}px">
			<label class="field">
				<span>{t('accounts.theme.name')}</span>
				<input type="text" autocomplete="off" maxlength={SCHEMA.nameMax} bind:value={draft.name} data-testid="theme-editor-name" />
			</label>

			<section aria-labelledby="th-ed-c">
				<h3 id="th-ed-c">{t('accounts.theme.colours')}</h3>
				{#if modes.length > 1}<SegmentedControl label={t('accounts.theme.colours')} options={modeTabs} bind:value={editMode} size="sm" />{/if}
				<div class="preview" data-testid="theme-editor-preview" data-mode={editMode}><ThemeCards themes={[{ key: 'draft', file: shownDraft }]} selected="draft" onpick={() => {}} label={t('accounts.theme.editorTitle')} /></div>
				<ul class="colours">
					{#each SCHEMA.palette.filter((k) => !k.startsWith('logo-')) as key (key)}
						{@const r = READ.has(key) ? ratio(key) : 0}
						<li>
							<label class="col">
								<input type="color" value={hexOf(draft[editMode]?.[key] ?? (BUILT_IN[0][editMode] as Record<string, string>)?.[key] ?? '#000000')} oninput={(e) => setColour(key, e.currentTarget.value)} data-testid="theme-editor-{key}" />
								<span class="cname">{t('accounts.theme.c.' + key)}</span>
							</label>
							{#if r}<span class="badge" class:low={r < SCHEMA.minContrast} title={r < SCHEMA.minContrast ? t('accounts.theme.contrastLow') : t('accounts.theme.contrastOk')}>{r}:1</span>{/if}
						</li>
					{/each}
				</ul>
				<p class="hint">{t('accounts.theme.contrastHint')}</p>
				<h3 id="th-ed-l" class="sub">{t('accounts.theme.logo')}</h3>
				<div class="logo-row">
					<div class="logo-prev" data-theme={editMode} style={logoVars}><BrandMark size={56} logo={draft.effects.logo} /></div>
					<ul class="colours" aria-labelledby="th-ed-l">
						{#each LOGO as key (key)}
							<li>
								<label class="col">
									<input type="color" value={hexOf(draft[editMode]?.[key] ?? (BUILT_IN[0][editMode] as Record<string, string>)?.[key] ?? '#000000')} oninput={(e) => setColour(key, e.currentTarget.value)} data-testid="theme-editor-{key}" />
									<span class="cname">{t('accounts.theme.c.' + key)}</span>
								</label>
							</li>
						{/each}
					</ul>
				</div>
				<h3 id="th-ed-ld" class="sub">{t('accounts.theme.loading')}</h3>
				<div class="logo-row">
					<div class="logo-prev" data-theme={editMode} style={logoVars} data-testid="theme-editor-loading-preview">
						<div class="ld" aria-hidden="true">
							<svg viewBox="0 0 100 100"><circle cx="50" cy="50" r="46" fill="none" stroke="var(--logo-track)" stroke-width="1.6" /></svg>
							<span class="ld-mark"><BrandMark size={40} logo={draft.effects.logo} /></span>
							<svg class="ld-ring" viewBox="0 0 100 100"><circle cx="50" cy="50" r="46" fill="none" stroke="var(--logo-ring)" stroke-width="1.8" stroke-linecap="round" stroke-dasharray="60 229" /></svg>
						</div>
					</div>
					<ul class="colours" aria-labelledby="th-ed-ld">
						{#each LOADER as key (key)}
							<li>
								<label class="col">
									<input type="color" value={hexOf(draft[editMode]?.[key] ?? (BUILT_IN[0][editMode] as Record<string, string>)?.[key] ?? '#000000')} oninput={(e) => setColour(key, e.currentTarget.value)} data-testid="theme-editor-{key}" />
									<span class="cname">{t('accounts.theme.c.' + key)}</span>
								</label>
							</li>
						{/each}
					</ul>
				</div>
			</section>

			<div class="side">
			<section aria-labelledby="th-ed-ty">
				<h3 id="th-ed-ty">{t('accounts.theme.type')}</h3>
				<div class="line">
					<span>{t('accounts.theme.font')}</span>
					<SegmentedControl label={t('accounts.theme.font')} size="sm" options={[{ value: 'geist', label: 'Geist' }, { value: 'anton', label: 'Anton' }, { value: 'chakra', label: 'Chakra Petch' }, { value: 'vt323', label: 'VT323' }, { value: 'serif', label: 'Serif' }, { value: 'system', label: t('accounts.theme.system') }]} bind:value={draft.type.display} />
				</div>
				<label class="switch"><input type="checkbox" bind:checked={draft.type.uppercase} /><span class="sw" aria-hidden="true"></span><span>{t('accounts.theme.uppercase')}</span></label>
			</section>

			<section aria-labelledby="th-ed-sh">
				<h3 id="th-ed-sh">{t('accounts.theme.shape')}</h3>
				<label class="line range">
					<span>{t('accounts.theme.radius')}</span>
					<input type="range" min={SCHEMA.shape.radius[0]} max={SCHEMA.shape.radius[1]} step="1" bind:value={draft.shape.radius} data-testid="theme-editor-radius" />
					<output>{draft.shape.radius}px</output>
				</label>
				<div class="line">
					<span>{t('accounts.theme.shadow')}</span>
					<SegmentedControl label={t('accounts.theme.shadow')} size="sm" options={[{ value: 'soft', label: t('accounts.theme.shadowSoft') }, { value: 'none', label: t('accounts.theme.none') }, { value: 'hard', label: t('accounts.theme.shadowHard') }]} bind:value={draft.shape.shadow} />
				</div>
				<div class="line">
					<span>{t('accounts.theme.controls')}</span>
					<SegmentedControl label={t('accounts.theme.controls')} size="sm" options={[{ value: 'modern', label: t('accounts.theme.controlsModern') }, { value: 'square', label: t('accounts.theme.controlsSquare') }, { value: 'classic', label: t('accounts.theme.controlsClassic') }]} bind:value={draft.shape.controls} />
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
				<label class="line">
					<span>{t('accounts.theme.particles')}</span>
					<select class="pick" bind:value={draft.effects.particles} data-testid="theme-editor-particles">
						{#each SCHEMA.effects.particles as p (p)}<option value={p}>{p === 'none' ? t('accounts.theme.none') : t('accounts.theme.p.' + p)}</option>{/each}
					</select>
				</label>
				{#if draft.effects.particles !== 'none'}
					<label class="line range">
						<span>{t('accounts.theme.amount')}</span>
						<input type="range" min={SCHEMA.effects.amount[0]} max={SCHEMA.effects.amount[1]} step="5" bind:value={draft.effects.amount} data-testid="theme-editor-amount" />
						<output>{draft.effects.particles === 'aquarium' ? t('accounts.theme.fishCount', { n: fishCount(draft.effects.amount / 50) }) : draft.effects.particles === 'snow' ? t('accounts.theme.snow.' + snowLevel(draft.effects.amount)) : draft.effects.particles === 'neon' ? t('accounts.theme.rain.' + rainLevel(draft.effects.amount / 50)) : draft.effects.amount}</output>
					</label>
				{/if}
				<div class="line">
					<span>{t('accounts.theme.logoDecor')}</span>
					<SegmentedControl label={t('accounts.theme.logoDecor')} size="sm" options={[{ value: 'none', label: t('accounts.theme.none') }, { value: 'santa-hat', label: t('accounts.theme.logoSantaHat') }]} bind:value={draft.effects.logo} />
				</div>
			</section>
			</div>
		</div>
		<footer>
			{#if mine}<Button variant="destructive" disabled={busy} onclick={remove}>{t('accounts.theme.delete')}</Button>{/if}
			<Button variant="secondary" disabled={busy} onclick={reset}>{t('accounts.theme.reset')}</Button>
			<Button variant="primary" {busy} disabled={busy} onclick={save} data-testid="theme-editor-save">{t('accounts.theme.save')}</Button>
		</footer>
	</div>
{/if}

<style>
	/* One rhythm for the whole panel: 16px inset, 16px section padding, 28px swatches, 36px rows. */
	.editor { position: fixed; z-index: 60; inset-block: 12px; inset-inline-end: 12px; display: flex; flex-direction: column; width: min(720px, calc(100vw - 24px)); border-radius: var(--r-panel); background: var(--surface-1); box-shadow: var(--shadow-modal), 0 0 0 1px var(--line); color: var(--text); --row: 36px; --sw: 28px; }
	@media (max-width: 767px) {
		.editor { inset: auto 0 0 0; width: 100%; height: 60dvh; border-radius: var(--r-modal) var(--r-modal) 0 0; padding-bottom: env(safe-area-inset-bottom); }
		/* ThemeCards already splits in two on phones; a half-width slot would crop the theme name. */
		.editor .preview { grid-template-columns: minmax(0, 1fr); }
	}
	header { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding-block: 12px; padding-inline: 16px 12px; box-shadow: inset 0 -1px 0 var(--line); }
	h2 { margin: 0; font: var(--t-headline); }
	.scroll { flex: 1; display: grid; align-content: start; padding: 0 16px 8px; overflow: auto; overscroll-behavior: contain; }
	.side { display: grid; align-content: start; }
	section { display: grid; align-content: start; gap: 12px; padding-block: 16px; box-shadow: inset 0 1px 0 var(--line); }
	h3 { display: flex; align-items: center; min-height: 20px; margin: 0; color: var(--text-muted); font: var(--t-caption); letter-spacing: .08em; text-transform: uppercase; }
	.field { display: grid; grid-template-columns: minmax(0, 1fr); gap: 8px; padding-block: 16px; font: var(--t-subhead); }
	/* The editor can open inside a settings card; keep that page's label-beside-field rule out. */
	.editor.editor .field { grid-template-columns: minmax(0, 1fr); }
	.editor.editor .field > span, .editor.editor .field > input { grid-area: auto; grid-column: 1; font: inherit; }
	.editor .field input { width: 100%; height: var(--row); padding: 0 12px; border: 0; border-radius: var(--r-btn); background: var(--surface-2); box-shadow: inset 0 0 0 1px var(--line-strong); color: var(--text); font: var(--t-body); }
	section :global(.ui-seg) { width: 100%; }
	/* Swatches: always two equal columns, one row height, names stay on one line (the grid drops to one column instead). The preview takes one column so its edges line up with the swatches. */
	.preview { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); column-gap: 12px; }
	.colours { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, var(--colw)), 1fr)); gap: 4px 12px; margin: 0; padding: 0; list-style: none; }
	.colours li { display: flex; align-items: center; justify-content: space-between; gap: 8px; min-width: 0; min-height: var(--row); }
	.col { display: flex; align-items: center; gap: 8px; cursor: pointer; }
	.col input { flex: none; width: var(--sw); height: var(--sw); padding: 0; border: 0; border-radius: 50%; background: none; cursor: pointer; transition: transform var(--dur-fast) var(--ease-out); }
	.col:active input { transform: scale(var(--press-round)); }
	.col input::-webkit-color-swatch-wrapper { padding: 0; }
	.col input::-webkit-color-swatch { border: 0; border-radius: 50%; box-shadow: inset 0 0 0 1px var(--line-strong); }
	@media (hover: hover) and (pointer: fine) { .col:hover input::-webkit-color-swatch { box-shadow: inset 0 0 0 1px var(--text-muted); } }
	.cname { font: var(--t-subhead); white-space: nowrap; }
	.badge { flex: none; min-width: 5ch; padding: 1px 6px; border-radius: var(--r-pill); background: color-mix(in srgb, var(--ok) 14%, transparent); color: var(--ok-text); font: var(--t-caption); line-height: 1.5; font-variant-numeric: tabular-nums; text-align: center; }
	.badge.low { background: color-mix(in srgb, var(--fail) 14%, transparent); color: var(--fail-text); }
	.hint { margin: 0; color: var(--text-muted); font: var(--t-footnote); }
	.sub { padding-top: 16px; box-shadow: inset 0 1px 0 var(--line); }
	/* Logo and Loading screen share one shape: 80px preview centred against two swatch columns (one when a name would not fit). */
	.logo-row { display: grid; grid-template-columns: 80px minmax(0, 1fr); gap: 8px; align-items: center; }
	.logo-row .colours { grid-template-columns: repeat(auto-fill, minmax(min(100%, var(--logow)), 1fr)); column-gap: 8px; }
	.logo-prev { display: grid; place-items: center; width: 80px; height: 80px; border-radius: var(--r-card); background: var(--bg); box-shadow: 0 0 0 1px var(--line); }
	/* Loading screen: the app's loader in miniature, logo inside the circle line with the arc turning. */
	.ld { position: relative; display: grid; place-items: center; width: 64px; height: 64px; }
	.ld svg { position: absolute; inset: 0; width: 100%; height: 100%; overflow: visible; }
	.ld-mark { display: grid; }
	.ld-ring { animation: ld-turn 1.17s linear infinite; }
	@keyframes ld-turn { to { transform: rotate(360deg); } }
	@media (prefers-reduced-motion: reduce) { .ld-ring { animation: none; } }
	/* Settings rows: label above, control full width; switches share the row height. */
	.line { display: grid; gap: 8px; font: var(--t-subhead); }
	.line.range { grid-template-columns: minmax(0, 1fr) auto; align-items: center; column-gap: 12px; }
	.line.range > span { grid-column: 1 / -1; }
	.line input[type='range'] { width: 100%; min-width: 0; height: var(--row); margin: 0; accent-color: var(--accent); }
	/* Particles: one native list (12 kinds would never fit a segmented row), same height and fill as the name field. */
	.pick { width: 100%; min-width: 0; height: var(--row); padding: 0 12px; border: 0; border-radius: var(--r-btn); background-color: var(--surface-2); box-shadow: inset 0 0 0 1px var(--line-strong); color: var(--text); font: var(--t-body); cursor: pointer; }
	.pick:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
	output { min-width: 4ch; color: var(--text-muted); font-variant-numeric: tabular-nums; text-align: end; }
	section > :global(.switch) { min-height: var(--row); }
	footer { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 8px; padding: 12px 16px; box-shadow: inset 0 1px 0 var(--line); }
	/* Wide screens: two equal columns split by a rule; colours on the left, text, shape and effects on the right, headers on one line. */
	@media (min-width: 768px) {
		.scroll { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); }
		.field { grid-column: 1 / -1; }
		.scroll > section { padding-inline-end: 16px; border-inline-end: 1px solid var(--line); }
		/* Logo and Loading screen rules run to the column divider like the section rules do. */
		.scroll > section > .sub { margin-inline-end: -16px; }
		.side > section { padding-inline-start: 16px; }
	}
</style>
