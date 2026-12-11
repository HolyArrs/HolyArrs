<!-- The theme grid: each card is a tiny page drawn with that theme's own colours (no pictures), with light and dark halves for themes that have both. -->
<script lang="ts">
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import Icon from '#lib/ui/Icon.svelte';
	import type { Mode, ThemeFile } from './theme-file.ts';

	let { themes, selected, onpick, label }: { themes: { key: string; file: ThemeFile; mine?: number; by?: string }[]; selected: string; onpick: (key: string) => void; label: string } = $props();

	const FONT: Record<string, string> = { anton: "'Anton', Impact, sans-serif", system: 'system-ui, sans-serif', geist: 'var(--font-ui)' };

	function modes(f: ThemeFile): Mode[] {
		return (['light', 'dark'] as Mode[]).filter((m) => f[m]);
	}

	function vars(f: ThemeFile, m: Mode): string {
		const p = f[m]!;
		const shadow = f.shape.shadow === 'hard' ? `2px 2px 0 ${p.text}` : f.shape.shadow === 'none' ? 'none' : '0 1px 3px rgb(0 0 0 / 18%)';
		return [
			`--p-bg:${p.bg}`, `--p-s1:${p['surface-1']}`, `--p-s2:${p['surface-2']}`, `--p-line:${p.line}`, `--p-text:${p.text}`, `--p-muted:${p['text-muted']}`,
			`--p-accent:${p.accent}`, `--p-ok:${p.ok}`, `--p-wait:${p.wait}`, `--p-fail:${p.fail}`,
			`--p-r:${Math.round(f.shape.radius / 2)}px`, `--p-bw:${f.shape.border}px`, `--p-shadow:${shadow}`,
			`--p-font:${FONT[f.type.display] ?? FONT.geist}`, `--p-case:${f.type.uppercase ? 'uppercase' : 'none'}`
		].join(';');
	}

	function modesWord(f: ThemeFile): string {
		const m = modes(f);
		return m.length === 2 ? t('accounts.theme.lightDark') : m[0] === 'light' ? t('accounts.theme.lightOnly') : t('accounts.theme.darkOnly');
	}

	// Arrow keys move between cards like a radio group; Tab leaves the grid.
	function keys(e: KeyboardEvent) {
		const step = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[e.key];
		if (!step) return;
		const all = [...(e.currentTarget as HTMLElement).querySelectorAll<HTMLButtonElement>('button[role=radio]')];
		const i = all.indexOf(document.activeElement as HTMLButtonElement);
		if (i < 0) return;
		e.preventDefault();
		const rtl = getComputedStyle(e.currentTarget as HTMLElement).direction === 'rtl' && (e.key === 'ArrowLeft' || e.key === 'ArrowRight');
		const next = all[(i + (rtl ? -step : step) + all.length) % all.length];
		next.focus();
		onpick(next.dataset.key!);
	}
</script>

<div class="cards" role="radiogroup" aria-label={label} tabindex="-1" onkeydown={keys}>
	{#each themes as th (th.key)}
		{@const on = th.key === selected}
		<button type="button" role="radio" aria-checked={on} tabindex={on || (!themes.some((x) => x.key === selected) && th === themes[0]) ? 0 : -1} class="tcard" class:on data-key={th.key} data-testid="theme-card-{th.key}" onclick={() => onpick(th.key)}>
			<span class="mini" aria-hidden="true">
				{#each modes(th.file) as m (m)}
					<span class="half" style={vars(th.file, m)}>
						<span class="side"><i></i><i></i><i></i></span>
						<span class="body">
							<b class="ttl">Aa</b>
							<span class="tile"><span class="ln"></span><span class="ln short"></span></span>
							<span class="row"><span class="btn"></span><span class="dot ok"></span><span class="dot wait"></span><span class="dot fail"></span></span>
						</span>
					</span>
				{/each}
			</span>
			<span class="meta">
				<span class="name">{th.file.name}</span>
				<span class="sub">{th.by ? t('accounts.theme.byPlugin', { name: th.by }) : modesWord(th.file)}</span>
				{#if on}<span class="tick"><Icon name="check" size={14} label={t('accounts.theme.inUse')} /></span>{/if}
			</span>
		</button>
	{/each}
</div>

<style>
	.cards { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, 168px), 1fr)); gap: 12px; }
	@media (max-width: 420px) { .cards { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; } }
	.tcard { display: grid; align-content: start; align-self: stretch; gap: 8px; min-width: 0; padding: 6px 6px 10px; border: 0; border-radius: var(--r-card); background: var(--surface-1); box-shadow: var(--theme-card, 0 0 0 1px var(--line)); color: var(--text); font: inherit; text-align: start; cursor: pointer; transition: box-shadow 150ms ease, transform 150ms ease; }
	.tcard:hover { box-shadow: 0 0 0 1px var(--line-strong); }
	.tcard.on { box-shadow: 0 0 0 2px var(--accent); }
	.tcard:focus-visible { outline: 2px solid var(--accent); outline-offset: 3px; }
	.tcard:active { transform: scale(.98); }
	@media (prefers-reduced-motion: reduce) { .tcard { transition: none; } .tcard:active { transform: none; } }
	.mini { display: flex; overflow: hidden; aspect-ratio: 16 / 10; border-radius: calc(var(--r-card) - 4px); box-shadow: 0 0 0 1px var(--line); }
	.half { flex: 1 1 0; display: flex; min-width: 0; background: var(--p-bg); color: var(--p-text); }
	.side { display: grid; align-content: start; gap: 4px; width: 18%; padding: 8px 4px; background: var(--p-s1); box-shadow: inset -1px 0 0 var(--p-line); }
	.side i { display: block; height: 3px; border-radius: 2px; background: var(--p-muted); opacity: .55; }
	.side i:first-child { background: var(--p-accent); opacity: 1; }
	.body { flex: 1; display: grid; align-content: start; gap: 6px; min-width: 0; padding: 7px; }
	.ttl { font: 700 13px/1 var(--p-font); text-transform: var(--p-case); letter-spacing: 0; }
	.tile { display: grid; gap: 3px; padding: 5px; border-radius: var(--p-r); background: var(--p-s1); box-shadow: var(--p-shadow), 0 0 0 var(--p-bw) var(--p-line); }
	.ln { display: block; height: 3px; border-radius: 2px; background: var(--p-text); opacity: .7; }
	.ln.short { width: 60%; background: var(--p-muted); }
	.row { display: flex; align-items: center; gap: 3px; }
	.btn { width: 40%; height: 7px; margin-inline-end: auto; border-radius: var(--p-r); background: var(--p-accent); }
	.dot { width: 5px; height: 5px; border-radius: 50%; }
	.dot.ok { background: var(--p-ok); }
	.dot.wait { background: var(--p-wait); }
	.dot.fail { background: var(--p-fail); }
	.meta { position: relative; display: grid; gap: 1px; min-width: 0; padding-inline: 4px 22px; }
	.name { overflow: hidden; font: 600 14px/1.3 var(--font-ui); text-overflow: ellipsis; white-space: nowrap; }
	.sub { color: var(--text-muted); font: var(--t-footnote); }
	.tick { position: absolute; inset-inline-end: 2px; top: 2px; display: grid; place-items: center; width: 18px; height: 18px; border-radius: 50%; background: var(--accent); color: var(--text-on-red, #fff); }
</style>
