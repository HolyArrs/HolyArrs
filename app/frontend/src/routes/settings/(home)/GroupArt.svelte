<script lang="ts">
	// One Settings home card's picture: this Library's posters, releases coming down, the people on this install, the apps it links to, a rack with a heartbeat. Where the install has no posters or people yet, the card draws the same idea in line art: one line weight, one red detail. Everything is sized from the art box itself (container units), and hover moves only the whole box (the card does that), never a piece inside it.
	import { initials, type Person } from './pick.ts';
	import { coverFor } from '#lib/music/index.ts';
	import plex from 'simple-icons/icons/plex.svg?raw';
	import jellyfin from 'simple-icons/icons/jellyfin.svg?raw';
	import emby from 'simple-icons/icons/emby.svg?raw';
	import discord from 'simple-icons/icons/discord.svg?raw';
	import telegram from 'simple-icons/icons/telegram.svg?raw';
	import ntfy from 'simple-icons/icons/ntfy.svg?raw';
	import Icon from '#lib/ui/Icon.svelte';
	import { to } from '#lib/core/paths.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';

	let { group, posters = [], people = [], waiting = 0 }: { group: string; posters?: string[]; people?: Person[]; waiting?: number } = $props();

	// The loops run only while the card is on screen and the tab is in front (and never under reduced motion: the CSS holds the last frame).
	function playWhenSeen(node: HTMLElement) {
		let seen = false;
		const set = () => node.toggleAttribute('data-paused', !seen || document.hidden);
		const io = new IntersectionObserver(([e]) => {
			seen = e.isIntersecting;
			set();
		});
		io.observe(node);
		document.addEventListener('visibilitychange', set);
		set();
		return () => {
			io.disconnect();
			document.removeEventListener('visibilitychange', set);
		};
	}

	const d = (svg: string) => / d="([^"]+)"/.exec(svg)?.[1] ?? '';
	const LOGOS = [
		{ k: 'plex', color: '#EBAF00', path: d(plex), x: '20%', y: '26%' },
		{ k: 'jellyfin', color: '#00A4DC', path: d(jellyfin), x: '80%', y: '26%' },
		{ k: 'emby', color: '#52B54B', path: d(emby), x: '20%', y: '74%' },
		{ k: 'discord', color: '#5865F2', path: d(discord), x: '80%', y: '74%' }
	];
	const TINTS = ['linear-gradient(160deg,#6b7d88,#3d4a52)', 'linear-gradient(160deg,#82709a,#4f4462)', 'linear-gradient(160deg,#94795a,#5f4b36)', 'linear-gradient(160deg,#5f7b97,#384d62)'];

	// Library: a tilted poster wall (twelve slots, repeated when the Library is small).
	const shelfP = $derived(posters.length >= 3 ? Array.from({ length: 12 }, (_, i) => posters[i % posters.length]) : []);
	const rel = $derived(posters.length >= 3 ? [posters[(posters.length > 7 ? 7 : 2) % posters.length], posters[(posters.length > 3 ? 3 : 1) % posters.length], posters[(posters.length > 4 ? 4 : 0) % posters.length]] : []);
	// The owner sits in the middle (or you, when the owner is not known), the others around.
	const crowd = $derived([...people].sort((a, b) => Number(!!b.owner) - Number(!!a.owner)).slice(0, 5));
	// Quality: a wall of quality labels gliding in rows; one at a time lights up with a check.
	const QROWS = [
		['4K', 'HDR', '1080p', 'DV', '720p'],
		['Atmos', 'x265', '2160p', 'DTS-HD', 'AV1'],
		['480p', 'HDR10+', 'Remux', '5.1', 'WEB-DL'],
		['TrueHD', '10-bit', 'BluRay', '7.1', 'H.264']
	];
	// The order the labels light in (0-19), scattered across the wall.
	const QLIT = [
		[0, 7, 14, 3, 18],
		[11, 1, 16, 9, 5],
		[17, 12, 4, 19, 8],
		[6, 15, 10, 2, 13]
	];
	// Alerts: five anonymous alert cards with real app logos; the newest drops in at the top and pushes the rest down.
	const ALERTS = [
		{ k: 'discord', color: '#5865F2', path: d(discord) },
		{ k: 'telegram', color: '#26A5E4', path: d(telegram) },
		{ k: 'ntfy', color: '#317F6F', path: d(ntfy) },
		{ k: 'email', color: '', path: '' },
		{ k: 'pushover', color: '#249df1', path: '' }
	];
	const more = $derived(people.length - crowd.length);

	// Line art pieces.
	const poster = (x: number, y: number, w: number, h: number, ac = false) =>
		`<g><rect class="o${ac ? ' ac' : ''}" x="${x}" y="${y}" width="${w}" height="${h}" rx="4"/><path class="${ac ? 'ac' : ''}" d="M${x + 8} ${y + h - 14} l${w * 0.28} -${h * 0.26} l${w * 0.2} ${h * 0.16} l${w * 0.14} -${h * 0.1} l${w * 0.24} ${h * 0.2}"/><circle class="${ac ? 'ac' : ''}" cx="${x + w * 0.7}" cy="${y + h * 0.28}" r="${Math.max(5, w * 0.08)}"/></g>`;
	const shelf = (y: number) => `<path d="M-40 ${y}H360"/>`;
	const libLine = shelf(196) + poster(6, 74, 78, 122) + poster(96, 52, 86, 144) + poster(194, 20, 94, 176, true) + `<g transform="rotate(10 300 196)">${poster(292, 66, 80, 130)}</g>`;
	const libTall = libLine + `<g transform="translate(0 -200)">${shelf(196) + poster(20, 56, 90, 140) + poster(122, 86, 74, 110) + `<g transform="rotate(-8 230 196)">${poster(208, 40, 96, 156)}</g>`}</g>`;
	const rc = (x: number, y: number, w: number, h: number, p: number, ac = false) => {
		const pw = ((h - 14) * 2) / 3;
		return `<rect class="o" x="${x}" y="${y}" width="${w}" height="${h}" rx="8"/><rect class="o" x="${x + 8}" y="${y + 7}" width="${pw}" height="${h - 14}" rx="3"/><path d="M${x + pw + 22} ${y + 16}h${w * 0.42}"/><path class="fa" d="M${x + pw + 22} ${y + 28}h${w * 0.26}"/><path class="fa" d="M${x + pw + 22} ${y + h - 14}h${w - pw - 36}"/><path class="${ac ? 'ac run' : ''}" d="M${x + pw + 22} ${y + h - 14}h${(w - pw - 36) * p}"/>`;
	};
	const dlLine = rc(64, 8, 280, 54, 1) + rc(40, 70, 290, 58, 0.7) + rc(16, 136, 304, 64, 0.42, true) + `<path class="ac" d="M28 18v34m-10-10 10 10 10-10"/>`;
	const bust = (x: number, y: number, r: number, ac = false) => `<path class="o${ac ? ' ac' : ''}" d="M${x - r * 2.1} 214C${x - r * 2.1} ${y + r * 1.3} ${x + r * 2.1} ${y + r * 1.3} ${x + r * 2.1} 214Z"/><circle class="o${ac ? ' ac' : ''}" cx="${x}" cy="${y}" r="${r}"/>`;
	const pplLine = bust(66, 96, 26) + bust(254, 90, 26) + bust(160, 106, 34, true) + `<path class="fa dash" d="M-20 206H340"/>`;
</script>

<span class="sx-art" data-g={group} aria-hidden="true" {@attach playWhenSeen}>
	{#if group === 'library'}
		{#if shelfP.length}
			<span class="shelf">{#each shelfP as src, i (i)}<img {src} alt="" decoding="async" />{/each}</span>
		{:else}
			<svg class="la w" viewBox="0 0 320 200" preserveAspectRatio="xMidYMax slice">{@html libLine}</svg>
			<svg class="la t" viewBox="40 -150 240 350" preserveAspectRatio="xMidYMax slice">{@html libTall}</svg>
		{/if}
	{:else if group === 'downloads'}
		{#if rel.length}
			<span class="rel">
				{#each rel as src, i (i)}
					<span class="r" style="--p: {['100%', '72%', '38%'][i]}"><img {src} alt="" decoding="async" /><span class="ln"><i></i><i></i></span><span class="pg"><b></b></span></span>
				{/each}
			</span>
		{:else}
			<svg class="la" viewBox="0 0 320 200" preserveAspectRatio="xMidYMax slice">{@html dlLine}</svg>
		{/if}
	{:else if group === 'users'}
		{#if crowd.length}
			<span class="ppl" data-n={crowd.length}>
				{#each crowd as p, i (p.name + i)}
					<span class="p" style="--bg: {TINTS[i % 4]}; --k: {i}; z-index: {10 - i}" class:me={i === 0}>
						<span class="sp"><span class="av">{#if p.avatar}<img src={coverFor(p.avatar, 160).src} alt="" decoding="async" />{:else}{initials(p.name)}{/if}</span></span>
						{#if i === 0}<span class="lock"><Icon name="key" size={14} stroke={2} /></span>{/if}
						{#if i === Math.min(1, crowd.length - 1) && waiting > 0}<span class="wait" class:solo={crowd.length === 1}>{t('frame.nav.waiting', { n: waiting })}</span>{/if}
					</span>
				{/each}
				{#if more > 0}<span class="p more" style="--k: 5"><span class="sp"><span class="av">+{more}</span></span></span>{/if}
			</span>
		{:else}
			<svg class="la" viewBox="0 0 320 200" preserveAspectRatio="xMidYMax slice">{@html pplLine}</svg>
		{/if}
	{:else if group === 'quality'}
		<span class="qual">
			{#each QROWS as row, r (r)}
				<span class="qr" style="--r: {r}">
					{#each [0, 1] as copy (copy)}
						{#each row as b, i (b)}
							<span class="bd" style="--n: {QLIT[r][i]}"><span class="tx" data-t={b}></span>{#if copy === 0}<span class="on"><span class="tx" data-t={b}></span><svg viewBox="0 0 24 24"><path d="M5 12.5l4.5 4.5L19 7.5" /></svg></span>{/if}</span>
						{/each}
					{/each}
				</span>
			{/each}
		</span>
	{:else if group === 'notifications'}
		<span class="ntf">
			{#each ALERTS as a, i (a.k)}
				<span class="sk" style="--k: {i}">
					<span class="lg">{#if a.path}<svg viewBox="0 0 24 24"><path fill={a.color} d={a.path} /></svg>{:else if a.color}<b style="background: {a.color}">P</b>{:else}<svg class="st" viewBox="0 0 24 24"><path d="M4 6h16v12H4zM4.5 6.5 12 13l7.5-6.5" /></svg>{/if}</span>
					<span class="ln"><i></i><i></i></span>
					<span class="nd"></span>
				</span>
			{/each}
		</span>
	{:else if group === 'connections'}
		<span class="apps">
			<svg class="cab" viewBox="0 0 100 100" preserveAspectRatio="none"><path d="M50 50 C40 38 28 30 20 26M50 50 C60 38 72 30 80 26M50 50 C40 62 28 70 20 74M50 50 C60 62 72 70 80 74" /></svg>
			{#each LOGOS as l (l.k)}
				<span class="tile" style="--x: {l.x}; --y: {l.y}"><svg viewBox="0 0 24 24"><path fill={l.color} d={l.path} /></svg></span>
			{/each}
			<span class="tile hub"><img src={to('/brand/mark-color-on-dark.svg')} alt="" /></span>
		</span>
	{:else if group === 'system'}
		<span class="srv">
			<svg class="pulse" viewBox="0 0 400 60" preserveAspectRatio="none"><path class="base" d="M0 34H120l10-20 12 38 10-30 8 12H260l8-10 8 10H400" /><path d="M0 34H120l10-20 12 38 10-30 8 12H260l8-10 8 10H400" /></svg>
			{#each [0, 1, 2] as k (k)}<span class="u" style="--k: {k}"><span class="led"></span><span class="bay"></span><span class="vent"></span><span class="bay"></span></span>{/each}
		</span>
	{/if}
</span>

<style>
	/* The art box: everything under the words, edge to edge, sized per card. */
	.sx-art {
		--art-top: 88px;
		--tile: color-mix(in srgb, var(--surface-1) 92%, transparent);
		--tile-line: var(--line);
		--art-shadow: rgb(0 0 0 / 0.22);
		--ln: var(--text-muted);
		--occl: var(--surface-1);
		position: absolute; left: 0; right: 0; bottom: 0; top: var(--art-top);
		display: block; overflow: hidden; pointer-events: none; container-type: size;
		/* Hover lifts the whole box (the card sets the scale), never its pieces. */
		transform-origin: 50% 100%;
	}
	.sx-art[data-g='library'] { --art-top: 104px; }
	@media (max-width: 767px) {
		.sx-art { --art-top: 66px; }
		.sx-art[data-g='library'] { --art-top: 70px; }
	}
	.sx-art > :global(*) { position: absolute; inset: 0; }
	.sx-art img { display: block; }
	svg { display: block; width: 100%; height: 100%; }

	/* Library: a poster wall turned a little, running past every edge. */
	.shelf img { position: absolute; display: block; aspect-ratio: 2 / 3; object-fit: cover; border-radius: 10px; box-shadow: 0 10px 28px var(--art-shadow); outline: 1px solid var(--tile-line); outline-offset: -1px; background: var(--surface-2); }

	.shelf { inset: -30cqh -30cqw; display: grid; grid-template-columns: repeat(4, 1fr); gap: 2.4cqw; align-content: center; transform: rotate(-12deg); }
	.shelf img { position: static; width: 100%; }
	.shelf img:nth-child(odd) { transform: translateY(18%); }
	@container (orientation: landscape) { .shelf { grid-template-columns: repeat(6, 1fr); } }

	/* Downloads: three releases coming down, filling the box. */
	.rel .r { position: absolute; overflow: hidden; background: var(--tile); border: 1px solid var(--tile-line); box-shadow: 0 1cqh 4cqh var(--art-shadow); border-radius: 12px; }
	.rel img { display: block; aspect-ratio: 2 / 3; object-fit: cover; background: var(--surface-2); }
	.rel .ln { display: flex; flex-direction: column; gap: 2.6cqh; min-width: 0; }
	.rel .ln i { display: block; height: max(5px, 2.6cqh); border-radius: 2cqh; background: var(--line-strong, var(--line)); }
	.rel .ln i:nth-child(2) { width: 60%; background: var(--line); }
	.rel .pg { position: relative; display: block; height: max(5px, 2.2cqh); border-radius: 2cqh; background: var(--line); overflow: hidden; }
	.rel .pg b { position: absolute; inset: 0 auto 0 0; width: var(--p); background: var(--text-muted); border-radius: inherit; overflow: hidden; }
	.rel .r:nth-child(3) .pg b { background: var(--accent); }
	.rel .r:nth-child(3) .pg b::after { content: ''; position: absolute; inset: 0; background: linear-gradient(90deg, transparent, rgb(255 255 255 / 0.55), transparent); transform: translateX(-100%); animation: sweep 2.4s var(--ease-glide) infinite; }

	.rel .r { left: calc((2 - var(--k)) * 4cqw + 5cqw); right: 5cqw; height: calc((100cqh - 5cqh - 16px) / 3); top: calc(var(--k) * ((100cqh - 5cqh - 16px) / 3 + 8px)); display: grid; grid-template-columns: auto 1fr; grid-template-rows: 1fr auto; column-gap: 4cqw; padding-right: 4cqw; }
	.rel img { height: 100%; grid-row: span 2; }
	.rel .ln { align-self: end; padding-bottom: 1.6cqh; }
	.rel .pg { margin-bottom: 18%; }
	.rel .r:nth-child(1) { --k: 0; }
	.rel .r:nth-child(2) { --k: 1; }
	.rel .r:nth-child(3) { --k: 2; }
	.rel .r:nth-child(1) { opacity: 0.7; }
	.rel .r:nth-child(2) { opacity: 0.88; }

	.rel .r:nth-child(3)::after { content: none; }

	/* People: you in the middle, the others around you. */
	.ppl .p { position: absolute; display: flex; flex-direction: column; align-items: center; gap: 1.6cqh; min-width: 0; }
	.ppl .av { display: grid; place-items: center; width: var(--s); aspect-ratio: 1; border-radius: 50%; overflow: hidden; background: var(--bg, var(--surface-2)); color: #fff; font: 600 calc(var(--s) * 0.36) / 1 var(--font-display, var(--font-ui)); border: 3px solid var(--occl); box-shadow: 0 4px 14px var(--art-shadow); }
	.ppl .av img { width: 100%; height: 100%; object-fit: cover; }
	.ppl .me .av { box-shadow: 0 0 0 2px var(--accent), 0 4px 14px var(--art-shadow); }
	.ppl .more .av { background: var(--surface-2); color: var(--text); font-size: calc(var(--s) * 0.3); }

	.ppl { --s: min(54cqh, 38cqw); --o: min(32cqh, 26cqw); }
	.ppl .p { left: 50%; top: 47%; transform: translate(-50%, -50%); }
	.ppl .p:not(.me) { --s: min(26cqh, 18cqw); }
	.ppl .p:nth-child(2) { left: calc(50% - var(--o) * 1.25); top: calc(47% - var(--o) * 0.6); }
	.ppl .p:nth-child(3) { left: calc(50% + var(--o) * 1.25); top: calc(47% - var(--o) * 0.5); }
	.ppl .p:nth-child(4) { left: calc(50% - var(--o) * 1.15); top: calc(47% + var(--o) * 0.75); }
	.ppl .p:nth-child(5), .ppl .more { left: calc(50% + var(--o) * 1.2); top: calc(47% + var(--o) * 0.7); }
	.ppl .p:nth-child(5) ~ .more { display: none; }

	@keyframes sweep { to { transform: translateX(100%); } }

	/* Linked apps: the apps it talks to, wired to HolyArrs. */
	.apps .cab path { fill: none; stroke: var(--line-strong, var(--line)); stroke-width: 1.5; vector-effect: non-scaling-stroke; stroke-dasharray: 4 5; }
	.apps .tile { position: absolute; width: min(30cqh, 21cqw); aspect-ratio: 1; border-radius: 24%; background: var(--tile); border: 1px solid var(--tile-line); box-shadow: 0 1.2cqh 4cqh var(--art-shadow); display: grid; place-items: center; left: calc(var(--x) - min(15cqh, 10.5cqw)); top: calc(var(--y) - min(15cqh, 10.5cqw)); }
	.apps .tile svg { width: 56%; height: 56%; }
	.apps .hub { width: min(38cqh, 26cqw); left: calc(50% - min(19cqh, 13cqw)); top: calc(50% - min(19cqh, 13cqw)); z-index: 2; background: #1c1d21; border-color: rgb(255 255 255 / 0.12); }
	.apps .hub img { width: 62%; height: 62%; }

	/* Server: a rack with a slow heartbeat. */
	.srv .u { position: absolute; left: 8cqw; right: 8cqw; height: 18cqh; top: calc(var(--k) * 23cqh + 30cqh); background: linear-gradient(180deg, var(--tile), color-mix(in srgb, var(--tile) 80%, var(--text) 8%)); border: 1px solid var(--tile-line); border-radius: 3cqh; box-shadow: 0 1cqh 4cqh var(--art-shadow); display: flex; align-items: center; gap: 3cqw; padding: 0 4cqw; }
	.srv .vent { flex: 1; height: 44%; background: repeating-linear-gradient(90deg, var(--line-strong, var(--line)) 0 2px, transparent 2px 7px); border-radius: 2px; opacity: 0.8; }
	.srv .bay { width: 14cqw; height: 44%; border-radius: 1.5cqh; background: var(--line); border: 1px solid var(--tile-line); }
	.srv .led { width: max(5px, 2.4cqh); aspect-ratio: 1; border-radius: 50%; background: var(--text-muted); }
	.srv .u:first-of-type .led { background: var(--accent); box-shadow: 0 0 2.5cqh var(--accent); }
	.srv .pulse { inset: 0 0 auto 0; height: 24cqh; }
	.srv .pulse path { fill: none; stroke: var(--accent); stroke-width: 2; vector-effect: non-scaling-stroke; stroke-linecap: round; stroke-linejoin: round; stroke-dasharray: 60 340; animation: pulse 3.6s linear infinite; }
	.srv .pulse .base { stroke: var(--line-strong, var(--line)); stroke-dasharray: none; animation: none; stroke-width: 1.2; }
	@keyframes pulse { from { stroke-dashoffset: 400; } to { stroke-dashoffset: 0; } }

	/* People drift: each circle bobs on its own slow loop (different lengths, so they never line up), and spreads out a little when the card is hovered. */
	.ppl .sp { display: block; transition: transform 420ms var(--ease-out); }
	.ppl .av { animation: bob calc(5.2s + var(--k, 0) * 0.7s) ease-in-out calc(var(--k, 0) * -1.3s) infinite alternate; }
	.ppl .me .av { animation-duration: 6.4s; }
	@keyframes bob { from { transform: translate(0, -3%); } to { transform: translate(2%, 4%); } }
	@media (hover: hover) and (pointer: fine) {
		:global(.sx-card:hover) .ppl .p:nth-child(2) .sp { transform: translate(-10%, -8%); }
		:global(.sx-card:hover) .ppl .p:nth-child(3) .sp { transform: translate(10%, -8%); }
		:global(.sx-card:hover) .ppl .p:nth-child(4) .sp { transform: translate(-10%, 8%); }
		:global(.sx-card:hover) .ppl .p:nth-child(5) .sp, :global(.sx-card:hover) .ppl .more .sp { transform: translate(10%, 8%); }
	}
	/* Sign-in: a small key on the middle circle with a soft ring breathing out of it. */
	.ppl .lock { position: absolute; right: calc(var(--s) * -0.04); bottom: calc(var(--s) * 0.02); display: grid; place-items: center; width: max(24px, calc(var(--s) * 0.3)); aspect-ratio: 1; border-radius: 50%; background: var(--accent); color: #fff; border: 2px solid var(--occl); z-index: 2; }
	.ppl .lock::after { content: ''; position: absolute; inset: -2px; border-radius: 50%; border: 2px solid var(--accent); opacity: 0; animation: ring 3.2s var(--ease-out) 1.2s infinite; }
	@keyframes ring { 0% { opacity: 0.7; transform: scale(1); } 60%, 100% { opacity: 0; transform: scale(1.9); } }
	/* "N waiting" pops on one circle a beat after the card lands, then stays. */
	.ppl .wait { position: absolute; left: 55%; bottom: 72%; padding: 3px 8px; border-radius: 999px; background: var(--accent); color: #fff; font: 600 11px/1.2 var(--font-ui); white-space: nowrap; box-shadow: 0 4px 12px var(--art-shadow); z-index: 3; transform-origin: 0 100%; animation: pop 420ms cubic-bezier(0.34, 1.56, 0.64, 1) calc(900ms + var(--i, 0) * 50ms) backwards; }
	.ppl .wait.solo { left: 60%; bottom: 80%; }
	@keyframes pop { from { opacity: 0; transform: scale(0.6) translateY(6px); } }
	.ppl[data-n='1'] .p { top: 50%; }

	/* Quality: a wall of labels in four rows that glide past each other (alternate directions, two copies per row so the loop has no seam); one label at a time lights red with a check. */
	.qual { --h: calc((100cqh - 4cqh - 18px - 24px) / 4); display: flex; flex-direction: column; justify-content: center; gap: 8px; padding: 18px 0 4cqh; }
	.qr { position: relative; display: flex; gap: 8px; width: max-content; height: var(--h); animation: q-glide calc(38s + var(--r) * 6s) linear infinite; will-change: transform; }
	.qr:nth-child(even) { animation-direction: reverse; }
	.bd { position: relative; flex: none; display: block; height: 100%; padding: 0 calc(var(--h) * 0.42); border-radius: calc(var(--h) * 0.18); background: var(--tile); border: 1px solid color-mix(in srgb, var(--text) 18%, transparent); box-shadow: 0 1px 2px var(--art-shadow); backface-visibility: hidden; }
	.qual .tx { display: grid; place-items: center; height: 100%; color: var(--text); font: 700 calc(var(--h) * 0.4) / 1 var(--font-display, var(--font-ui)); letter-spacing: 0; white-space: nowrap; -webkit-font-smoothing: antialiased; }
	/* The labels are drawn, not text: the card is a picture, so checkers and readers skip them. */
	.qual .tx::before { content: attr(data-t); }
	.qual .on { position: absolute; inset: -1px; display: flex; align-items: center; justify-content: center; gap: calc(var(--h) * 0.14); padding-left: calc(var(--h) * 0.1); border-radius: inherit; border: 1.5px solid var(--accent); background: color-mix(in srgb, var(--accent) 14%, var(--surface-1)); opacity: 0; animation: q-on 20s linear calc(var(--n) * 1s - 20s) infinite; }
	.qual .on .tx { color: var(--text); height: auto; }
	.qual .on svg { flex: none; width: calc(var(--h) * 0.38); height: calc(var(--h) * 0.38); fill: none; stroke: var(--accent); stroke-width: 3; stroke-linecap: round; stroke-linejoin: round; }
	@keyframes q-glide { from { transform: translateX(0); } to { transform: translateX(calc(-50% - 4px)); } }
	@keyframes q-on { 0% { opacity: 0; } 1.5%, 5% { opacity: 1; } 7%, 100% { opacity: 0; } }

	/* Notifications: anonymous alert cards with real app logos. A new one drops in at the top every 2.5s and pushes the older ones down; the newest carries the red dot. Slots sit 18px under the words; the clip keeps the drop-in from showing over them. */
	.ntf { clip-path: inset(10px -40px -60px -40px); }
	.ntf .sk { position: absolute; left: 16px; right: 16px; top: 18px; height: 62px; display: flex; align-items: center; gap: 12px; padding: 0 14px 0 12px; border-radius: 14px; background: var(--tile); border: 1px solid var(--tile-line); box-shadow: 0 1px 2px rgb(0 0 0 / 0.06), 0 12px 26px -16px rgb(0 0 0 / 0.42); transform-origin: 50% 0; animation: n-deck 12.5s calc(var(--k) * -2.5s - 1.5s) infinite; }
	:global([data-theme='dark']) .ntf .sk { box-shadow: 0 1px 2px rgb(0 0 0 / 0.5), 0 12px 26px -14px rgb(0 0 0 / 0.95); }
	.ntf .lg { flex: none; display: grid; place-items: center; width: 38px; height: 38px; border-radius: 27%; background: var(--tile); border: 1px solid var(--tile-line); box-shadow: 0 1px 1px rgb(0 0 0 / 0.05), 0 4px 10px -6px rgb(0 0 0 / 0.22); color: var(--text); }
	.ntf .lg svg { width: 60%; height: 60%; }
	.ntf .lg svg.st { fill: none; stroke: currentColor; stroke-width: 1.8; stroke-linecap: round; stroke-linejoin: round; }
	.ntf .lg b { display: grid; place-items: center; width: 64%; height: 64%; border-radius: 28%; color: #fff; font: 700 11.4px / 1 var(--font-ui); letter-spacing: -0.02em; }
	.ntf .ln { flex: 1; display: grid; gap: 8px; min-width: 0; }
	.ntf .ln i { display: block; height: 7px; border-radius: 4px; background: var(--line-strong, var(--line)); }
	.ntf .ln i + i { width: 58%; background: var(--line); }
	.ntf .nd { flex: none; width: 8px; height: 8px; border-radius: 50%; background: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft, color-mix(in srgb, var(--accent) 20%, transparent)); opacity: 0; animation: n-dot 12.5s var(--ease-out) calc(var(--k) * -2.5s - 1.5s) infinite; }
	/* Five slots of 20% each: drop in (spring), sit, glide one row down; the fifth fades out under the fourth row. */
	@keyframes n-deck {
		0% { transform: translateY(-34px) scale(0.96); opacity: 0; z-index: 6; animation-timing-function: var(--ease-spring); }
		4.4%, 20% { transform: translateY(0); opacity: 1; z-index: 5; animation-timing-function: var(--ease-in-out); }
		24.4%, 40% { transform: translateY(70px); opacity: 0.92; z-index: 4; animation-timing-function: var(--ease-in-out); }
		44.4%, 60% { transform: translateY(140px); opacity: 0.78; z-index: 3; animation-timing-function: var(--ease-in-out); }
		64.4%, 80% { transform: translateY(210px); opacity: 0.5; z-index: 2; animation-timing-function: var(--ease-out); }
		84.4%, 100% { transform: translateY(250px) scale(0.97); opacity: 0; z-index: 0; }
	}
	@keyframes n-dot { 0%, 3% { opacity: 0; transform: scale(0.4); } 6% { opacity: 1; transform: scale(1.25); } 8%, 19% { opacity: 1; transform: none; } 23%, 100% { opacity: 0; transform: scale(0.6); } }

	/* Off screen or in a background tab: every loop in the card holds still. */
	:global(.sx-art[data-paused] *), :global(.sx-art[data-paused] *::before), :global(.sx-art[data-paused] *::after) { animation-play-state: paused !important; }

	/* Line art fallback: one weight, one red. */
	.la { fill: none; stroke: var(--ln); stroke-width: 1.6; stroke-linecap: round; stroke-linejoin: round; }
	.la :global(*) { vector-effect: non-scaling-stroke; }
	.la :global(.o) { fill: var(--occl); }
	.la :global(.ac) { stroke: var(--accent); }
	.la :global(.fa) { stroke: var(--line-strong, var(--line)); }
	.la :global(.dash) { stroke-dasharray: 3 5; }
	.la :global(.run) { stroke-dasharray: 46 300; animation: pulse 4s linear infinite; }
	.la.t { display: none; }
	@container (orientation: portrait) { .la.w { display: none; } .la.t { display: block; } }

	@media (prefers-reduced-motion: reduce) {
		.rel .r:nth-child(3) .pg b::after, .srv .pulse path, .la :global(.run), .ppl .av, .ppl .lock::after, .ppl .wait, .qr, .qual .on, .ntf .sk, .ntf .nd { animation: none; }
		.ppl .sp { transition: none; }
		:global(.sx-card:hover) .ppl .sp { transform: none !important; }
		/* The still frame: the wall at rest with 4K checked; four alerts in their rows (the newest marked), the fifth hidden. */
		.qr:first-child .bd:first-child .on { opacity: 1; }
		.ntf .sk { transform: translateY(calc(var(--k) * 70px)); z-index: calc(5 - var(--k)); }
		.ntf .sk:nth-child(2) { opacity: 0.92; }
		.ntf .sk:nth-child(3) { opacity: 0.78; }
		.ntf .sk:nth-child(4) { opacity: 0.5; }
		.ntf .sk:nth-child(5) { opacity: 0; }
		.ntf .sk:first-child .nd { opacity: 1; }
	}
</style>
