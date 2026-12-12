<script lang="ts">
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import IconButton from '#lib/ui/IconButton.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import SidebarItem from './SidebarItem.svelte';
	import type { NavItem, NavSection } from './nav.ts';
	import type { Snippet } from 'svelte';

	// The sidebar: brand, sections and account footer. One selected fill slides between rows.
	let {
		id = 'sidebar',
		sections,
		collapsed,
		overlay = false,
		currentHref,
		link,
		brandHref,
		markSrc,
		ontoggle,
		onpick,
		toggle = $bindable(),
		footer,
		dotPanel,
		accordion = false
	}: {
		id?: string;
		sections: NavSection[];
		/** Icons only (72px). */
		collapsed: boolean;
		/** Shown over the content (tablet). */
		overlay?: boolean;
		currentHref: string | null;
		/** Turns an app path into a link (base path). */
		link: (href: string) => string;
		brandHref: string;
		markSrc: string;
		ontoggle: () => void;
		onpick?: () => void;
		toggle?: HTMLElement;
		footer?: Snippet;
		/** The list a row's red dot opens. */
		dotPanel?: Snippet<[() => void]>;
		/** Settings: one row per section, only the open section shows its pages, so the menu never scrolls. */
		accordion?: boolean;
	} = $props();

	// The open section follows the page you are on; clicking another section opens it and closes this one.
	const hereSection = $derived(sections.find((s) => s.items.some((i) => i.href === currentHref))?.id ?? null);
	let openId = $state<string | null>(null);
	$effect(() => { openId = hereSection; });

	let list = $state<HTMLElement>();
	let pill = $state<{ top: number; height: number; on: boolean; still: boolean }>({ top: 0, height: 0, on: false, still: true });

	// Move the selected fill to the current row after each change.
	$effect(() => {
		void currentHref;
		void collapsed;
		void sections;
		if (!list) return;
		const raf = requestAnimationFrame(() => {
			const row = list?.querySelector<HTMLElement>('[aria-current="page"]');
			if (!row || !list) return void (pill = { ...pill, on: false });
			const first = !pill.on;
			// Measure against the list: the row's own offsetTop is relative to its positioned <li>, which is always 0.
			const top = row.getBoundingClientRect().top - list.getBoundingClientRect().top;
			pill = { top, height: row.offsetHeight, on: true, still: first };
		});
		return () => cancelAnimationFrame(raf);
	});
	// Fade the bottom edge while more rows sit below, so a row never looks cut in half.
	let scroller = $state<HTMLElement>();
	let more = $state(false);
	const edge = () => { if (scroller) more = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight > 1; };
	$effect(() => {
		if (!scroller || !list) return;
		const ro = new ResizeObserver(edge);
		ro.observe(scroller);
		ro.observe(list);
		return () => ro.disconnect();
	});
	const key = (s: NavSection, i: NavItem) => `${s.id}:${i.href}:${i.label}`;
</script>

<aside {id} class="ui-sidebar" class:collapsed class:overlay aria-label={t('frame.sidebar.label')}>
	<div class="top">
		<a class="brand" href={brandHref} aria-label={t('frame.sidebar.home')} onclick={onpick}>
			<img src={markSrc} alt="" width="28" height="28" /><span class="word">HolyArrs</span>
		</a>
		<span class="tog">
			<IconButton bind:node={toggle} icon="sidebar" label={collapsed ? t('frame.sidebar.show') : t('frame.sidebar.hide')} aria-expanded={!collapsed} aria-controls={id} tipSide={collapsed ? 'right' : 'below'} onclick={ontoggle} />
		</span>
	</div>
	<nav aria-label={t('frame.tabs.main')} class="scroll" class:more bind:this={scroller} onscroll={edge}>
		<div class="list" bind:this={list}>
			<span class="pill" class:on={pill.on} class:still={pill.still} style="transform: translateY({pill.top}px); height: {pill.height}px" aria-hidden="true"></span>
			{#each sections as s (s.id)}
				<div class="section" class:acc={accordion}>
					{#if accordion}
						<button type="button" class="acc-row" class:open={openId === s.id} id="{id}-sec-{s.id}" aria-expanded={openId === s.id} aria-controls="{id}-list-{s.id}" aria-label={collapsed ? (s.label ?? undefined) : undefined} data-testid="settings-menu-section" onclick={() => (openId = openId === s.id ? null : s.id)}>
							{#if s.icon}<span class="ic"><Icon name={s.icon} size={19} /></span>{/if}
							<span class="label">{s.label}</span>
							{#if s.items.some((i) => i.dot) && openId !== s.id}<span class="flag" aria-hidden="true"></span>{/if}
							<span class="chev" aria-hidden="true"><Icon name={openId === s.id ? 'chevronUp' : 'chevronDown'} size={14} /></span>
						</button>
					{:else if s.label}<div class="sec" id="{id}-sec-{s.id}"><span class="t">{s.label}</span><span class="div" aria-hidden="true"></span></div>{/if}
					{#if !accordion || openId === s.id}
					<ul id="{id}-list-{s.id}" class:sub={accordion} aria-labelledby={s.label ? `${id}-sec-${s.id}` : undefined}>
						{#each s.items as item (key(s, item))}
							<li>
								<SidebarItem href={link(item.href)} label={item.label} icon={item.icon} current={currentHref === item.href} {collapsed} badge={item.badge} badgeLabel={item.badgeLabel} ring={item.ring} dot={item.dot} {dotPanel} badgeTestid={item.href === '/downloads' ? 'nav-decide' : undefined} onclick={onpick} />
							</li>
						{/each}
					</ul>
					{/if}
				</div>
			{/each}
		</div>
	</nav>
	{#if footer}<div class="foot">{@render footer()}</div>{/if}
</aside>

<style>
	.ui-sidebar {
		--w: var(--sidebar-expanded);
		position: fixed; z-index: 40; inset-block: 0; inset-inline: 0 auto; width: var(--w); display: flex; flex-direction: column;
		padding: 10px 10px 10px; background: var(--sidebar-bg); border-inline-end: 1px solid var(--line);
		backdrop-filter: saturate(180%) blur(20px); -webkit-backdrop-filter: saturate(180%) blur(20px);
		/* Expand: width grows first, labels fade in after. */
		transition: width var(--dur) var(--ease-out) 0ms, box-shadow var(--dur) var(--ease-out);
		--label-delay: var(--dur-fast);
	}
	.ui-sidebar.collapsed {
		--w: var(--sidebar-collapsed);
		/* Collapse: labels fade out first, then width shrinks. */
		transition: width var(--dur) var(--ease-out) var(--dur-fast), box-shadow var(--dur) var(--ease-out);
		--label-delay: 0ms;
	}
	@supports not (backdrop-filter: blur(1px)) { .ui-sidebar { background: var(--sidebar-solid); } }
	.overlay { box-shadow: var(--shadow-modal); background: var(--sidebar-solid); }
	.top { display: flex; align-items: center; justify-content: space-between; gap: 6px; min-height: 44px; padding: 0 2px 0 8px; margin-bottom: 6px; }
	.brand { display: flex; align-items: center; gap: 10px; min-width: 0; height: 40px; border-radius: 8px; font: var(--t-headline); font-size: 17px; letter-spacing: -0.02em; white-space: nowrap; overflow: hidden; }
	.brand img { flex: none; }
	.brand:focus-visible { outline: none; box-shadow: var(--focus-ring); }
	.word { transition: opacity var(--dur-fast) var(--ease-out) var(--label-delay); }
	.collapsed .word { opacity: 0; }
	.collapsed .top { flex-direction: column; align-items: center; padding: 0; gap: 4px; }
	.collapsed .brand { width: 40px; justify-content: center; }
	.collapsed .tog { display: none; }
	.collapsed .brand .word { display: none; }
	.scroll { flex: 1; min-height: 0; overflow-y: auto; overflow-x: hidden; margin: 0 -4px; padding: 0 4px; scrollbar-width: thin; }
	.list { position: relative; }
	.pill { position: absolute; z-index: 0; left: 0; right: 0; top: 0; border-radius: 9px; background: var(--surface-3); opacity: 0; transition: transform var(--dur) var(--ease-spring), height var(--dur) var(--ease-spring), opacity var(--dur-fast) var(--ease-out); }
	.pill.on { opacity: 1; }
	.pill.still { transition: opacity var(--dur-fast) var(--ease-out); }
	.section + .section { margin-top: 14px; }
	.sec { height: 26px; padding: 6px 12px 0; color: var(--text-muted); font: 600 12px/1.3 var(--font-ui); white-space: nowrap; overflow: hidden; position: relative; }
	.sec .t { transition: opacity var(--dur-fast) var(--ease-out) var(--label-delay); }
	.collapsed .sec .t { opacity: 0; }
	.div { position: absolute; left: 14px; right: 14px; top: 13px; height: 1px; background: var(--line-strong); opacity: 0; transition: opacity var(--dur-fast) var(--ease-out); }
	.collapsed .div { opacity: 1; }
	.collapsed .section + .section { margin-top: 2px; }
	/* Icons only: a thin divider instead of a heading, so every row fits on a laptop screen. */
	.collapsed .sec { height: 14px; padding-top: 0; }
	.collapsed .div { top: 7px; }
	.scroll.more { -webkit-mask-image: linear-gradient(to bottom, #000 calc(100% - 56px), transparent); mask-image: linear-gradient(to bottom, #000 calc(100% - 56px), transparent); }
	/* Short windows: a scrollbar that always shows, so a cut-off menu reads as scrollable. */
	@media (max-height: 800px) { .scroll.more { scrollbar-width: thin; scrollbar-color: var(--text-muted) transparent; } }
	ul { display: flex; flex-direction: column; gap: 2px; }
	li { position: relative; }
	/* Settings accordion: section rows, the open one's pages indented under it. */
	.acc + .acc { margin-top: 2px; }
	.acc-row { position: relative; z-index: 1; display: flex; align-items: center; gap: 10px; width: 100%; min-height: 36px; padding: 0 10px; border: 0; border-radius: 9px; background: none; color: var(--text); font: 600 14px/1.2 var(--font-ui); text-align: start; cursor: pointer; }
	.acc-row:hover { background: color-mix(in srgb, var(--text) 6%, transparent); }
	.acc-row:focus-visible { outline: none; box-shadow: var(--focus-ring); }
	.acc-row .ic { display: grid; place-items: center; width: 22px; color: var(--text-muted); }
	.acc-row .label { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.acc-row .chev { color: var(--text-muted); }
	.acc-row .flag { flex: none; width: 7px; height: 7px; border-radius: 50%; background: var(--fail); }
	.collapsed .acc-row { justify-content: center; padding: 0; }
	.collapsed .acc-row :is(.label, .chev) { display: none; }
	ul.sub { margin: 2px 0 6px; padding-inline-start: 12px; }
	.collapsed ul.sub { padding-inline-start: 0; }
	.foot { margin-top: 8px; padding-top: 8px; border-top: 1px solid var(--line); }
	/* Short windows (1366x768 and below, phones sideways): tighter rows so more of the menu shows above the account bar. */
	@media (max-height: 800px) {
		.ui-sidebar { padding-block: 6px; }
		.top { margin-bottom: 2px; }
		.section + .section { margin-top: 6px; }
		.sec { height: 20px; padding-top: 3px; }
		ul { gap: 0; }
	}
	@media (max-width: 767px) { .ui-sidebar { display: none; } }
</style>
