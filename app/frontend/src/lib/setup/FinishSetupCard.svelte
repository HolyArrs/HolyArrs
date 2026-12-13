<script lang="ts">
	// Setup was skipped after the account step: a small card (Home, Settings) reopens the wizard at its first unfinished step.
	// The X hides it until the server restarts.
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { to } from '#lib/core/paths.ts';
	import { session } from '#lib/core/session.svelte.ts';
	import Icon from '#lib/ui/Icon.svelte';

	// Leaving: the card lifts and fades, then its row closes (and takes the parent's gap with it, so nothing jumps).
	function leave(node: HTMLElement) {
		const still = matchMedia('(prefers-reduced-motion: reduce)').matches;
		const h = node.offsetHeight;
		const gap = parseFloat(getComputedStyle(node.parentElement ?? node).marginBottom) || 0;
		const card = node.firstElementChild as HTMLElement | null;
		return {
			duration: still ? 180 : 420,
			tick: (tv: number) => {
				const p = 1 - tv;
				const fade = Math.min(1, p / 0.4);
				if (card) {
					card.style.opacity = String(1 - fade);
					if (!still) {
						card.style.transform = `translateY(${-4 * fade}px) scale(${1 - 0.02 * fade})`;
						card.style.filter = `blur(${2 * fade}px)`;
					}
				}
				if (still) return;
				const c = Math.max(0, (p - 0.3) / 0.7);
				const e = 1 - (1 - c) ** 3;
				node.style.overflow = 'hidden';
				node.style.height = `${h * (1 - e)}px`;
				node.style.padding = `${4 * (1 - e)}px`;
				node.style.marginTop = `${-4 * (1 - e)}px`;
				node.style.marginBottom = `${-4 * (1 - e) - gap * e}px`;
			}
		};
	}

	function hide() {
		void session.hideSetupCard().catch(() => {});
	}
</script>

{#if session.s.setupSkipped && session.s.role === 'owner'}
	<div class="wrap" out:leave>
		<div class="card">
			<a class="go" href={to('/welcome?first=1')} data-testid="finish-setup">
				<span class="ic" aria-hidden="true"><Icon name="sliders" size={20} /></span>
				<span class="tx"><span class="tt">{t('welcome.finishSetup')}</span><span class="sub">{t('welcome.finishSetupAbout')}</span></span>
				<span class="btn"><span>{t('welcome.continue')}</span><b aria-hidden="true"><Icon name="arrow" size={14} /></b></span>
			</a>
			<span class="rail" aria-hidden="true"></span>
			<button class="x" type="button" aria-label={t('welcome.finishSetupHide')} title={t('welcome.finishSetupHide')} onclick={hide} data-testid="finish-setup-hide">
				<Icon name="x" size={14} />
			</button>
		</div>
	</div>
{/if}

<style>
	.wrap { padding: 4px; margin: -4px; }
	.card {
		--r: 16px;
		--edge: color-mix(in srgb, var(--accent) 22%, transparent);
		position: relative; display: flex; align-items: center; border-radius: var(--r-panel); border: 1px solid transparent; isolation: isolate;
		/* Same glass face as the Settings cards below it. */
		background: color-mix(in srgb, var(--surface-1) 52%, transparent);
		-webkit-backdrop-filter: blur(28px) saturate(1.6); backdrop-filter: blur(28px) saturate(1.6);
		box-shadow: inset 0 1px 0 rgb(255 255 255 / 0.18), 0 0 0 1px color-mix(in srgb, var(--text) 12%, transparent), 0 20px 50px -30px rgb(0 0 0 / 0.5);
		transition: box-shadow 0.2s var(--ease-out), transform 0.2s var(--ease-out);
	}
	.go { flex: 1; min-width: 0; display: flex; align-items: center; gap: 14px; min-height: 72px; padding: 14px 12px 14px 23px; color: inherit; text-decoration: none; border-radius: calc(var(--r-panel) - 1px); -webkit-tap-highlight-color: transparent; outline: none; }
	.go:focus-visible { box-shadow: 0 0 0 2px var(--surface-1), 0 0 0 4px var(--accent); }
	.ic { flex: none; display: grid; place-items: center; width: 40px; height: 40px; border-radius: 11px; background: var(--surface-1); color: var(--accent-text); box-shadow: 0 0 0 1px var(--edge), 0 2px 6px -3px color-mix(in srgb, var(--accent) 50%, transparent); }
	.tx { flex: 1; min-width: 0; display: grid; gap: 1px; }
	.tt, .sub { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
	.tt { font: 600 15px/1.3 var(--font-ui); letter-spacing: -0.011em; }
	.sub { font: var(--t-subhead); color: var(--text-muted); }
	.btn { flex: none; display: flex; align-items: center; gap: 8px; height: 34px; padding: 0 4px 0 14px; border-radius: 999px; background: var(--text); color: var(--bg); font: 600 13px/1 var(--font-ui); white-space: nowrap; transition: transform 0.15s var(--ease-out); }
	.btn b { display: grid; place-items: center; width: 26px; height: 26px; border-radius: 999px; background: color-mix(in srgb, var(--bg) 16%, transparent); transition: transform 0.25s var(--ease-out); }
	.rail { flex: none; width: 1px; height: 28px; background: var(--edge); }
	.x { flex: none; display: grid; place-items: center; width: 32px; height: 32px; margin: 0 15px 0 8px; padding: 0; border: 0; border-radius: 9px; background: none; color: color-mix(in srgb, var(--text) 55%, var(--accent)); cursor: pointer; -webkit-tap-highlight-color: transparent; transition: background-color 0.15s ease, transform 0.15s var(--ease-out); }
	.x:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
	@media (hover: hover) and (pointer: fine) {
		.card:has(.go:hover) { transform: translateY(-1px); box-shadow: 0 0 0 1px color-mix(in srgb, var(--accent) 34%, transparent), 0 12px 24px -14px color-mix(in srgb, var(--accent) 55%, transparent); }
		.card:has(.go:hover) .btn b { transform: translateX(2px); }
		.x:hover { background: color-mix(in srgb, var(--accent) 12%, transparent); }
	}
	.card:has(.go:active) .btn { transform: scale(0.96); }
	.x:active { transform: scale(0.96); }
	@media (prefers-reduced-motion: reduce) {
		.card, .btn, .btn b, .x { transition-property: background-color, box-shadow; }
		.card, .btn, .btn b, .x { transform: none !important; }
	}
	@media (max-width: 599px) {
		.go { gap: 12px; padding: 10px 10px 10px 12px; }
		.ic { width: 36px; height: 36px; border-radius: 10px; }
		.x { margin: 0 6px 0 4px; }
		.btn { display: none; }
	}
	@media (forced-colors: active) { .card { border-color: CanvasText; } }
</style>
