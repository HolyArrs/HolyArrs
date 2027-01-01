import { fileHere } from '#lib/mediafiles/index.ts';
import { type SheetEpisode } from '#lib/shows/index.ts';
import { editedName } from '#lib/downloads/index.ts';
import type { PickRulesView, SeasonSummary, ShowInfo, TitleView } from '#lib/core/types.ts';
import { allEpisodes } from '#lib/mediafiles/index.ts';
import { bytes } from '#lib/core/format.ts';
import { t, appLocale } from '#lib/core/i18n/i18n.svelte.ts';

// "Yesterday", "Tomorrow", "Sat, Oct 31" this year, else the date with its year.
function dayDiff(iso: string, local: boolean): number {
	const d = new Date(iso);
	// A bare day (no time) is the same day everywhere; a full time is the viewer's own day.
	const bare = !local && /^\d{4}-\d{2}-\d{2}(T00:00:00(\.0+)?Z)?$/.test(iso);
	const day = Date.UTC(bare ? d.getUTCFullYear() : d.getFullYear(), bare ? d.getUTCMonth() : d.getMonth(), bare ? d.getUTCDate() : d.getDate());
	const now = new Date();
	return Math.round((day - Date.UTC(now.getFullYear(), now.getMonth(), now.getDate())) / 864e5);
}

export function dayWords(iso: string, local = false): string {
	const d = new Date(iso);
	const bare = !local && /^\d{4}-\d{2}-\d{2}(T00:00:00(\.0+)?Z)?$/.test(iso);
	const y = bare ? d.getUTCFullYear() : d.getFullYear();
	const diff = dayDiff(iso, local);
	const now = new Date();
	if (diff === 0) return t('discover.titleLibraryWords.today');
	if (diff === -1) return t('discover.titleLibraryWords.yesterday');
	if (diff === 1) return t('discover.titleLibraryWords.tomorrow');
	const same = y === now.getFullYear();
	const zone = bare ? { timeZone: 'UTC' } : {};
	return d.toLocaleDateString(appLocale(), same ? { weekday: Math.abs(diff) < 7 ? 'short' : undefined, month: 'short', day: 'numeric', ...zone } : { month: 'short', day: 'numeric', year: 'numeric', ...zone });
}

// The day an episode row shows. While the air moment is still ahead, a show day already behind the viewer's today
// would read "Yesterday" next to "Not out yet", so the day of that same moment in the viewer's zone is shown.
export function airWords(day?: string, at?: string, now = Date.now()): string {
	const label = day || at;
	if (!label) return '';
	return at && Date.parse(at) > now && dayDiff(label, false) < 0 ? dayWords(at, true) : dayWords(label);
}

const epSources: Record<string, string> = { web_dl: 'WEB', webrip: 'WEB', bluray: 'BluRay', remux: 'Remux', hdtv: 'TV', dvd: 'DVD' };

// The quality of the file you have, as the status: "1080p WEB".
export function epQuality(e: SheetEpisode): string {
	const q = (fileHere(e.slots[0]) ? e.slots[0]?.file?.Quality : null) as { resolution?: number; source?: string } | null;
	return q ? [q.resolution ? `${q.resolution}p` : '', epSources[q.source ?? ''] ?? ''].filter(Boolean).join(' ') : '';
}

export function epFile(e: SheetEpisode): string {
	const f = e.slots[0]?.file;
	return f?.Size ? bytes(f.Size as number) : '';
}

export const epTone = (st: string, hasFile = false) => (st === 'have' || st === 'imported' || st === 'in_library' || st === 'kept' || (hasFile && st !== 'downloading' && st !== 'importing' && st !== 'searching') ? 'have' : st === 'downloading' || st === 'importing' || st === 'searching' ? 'downloading' : st === 'failed' ? 'failed' : 'missing');

/** A season switched on does nothing while the show itself is off: the season list says to turn the show on. */
export const showOffHint = (showKept: boolean, seasons: { keep_up_to_date: boolean }[]) => !showKept && seasons.some((s) => s.keep_up_to_date);

/** "Get all missing" only while the show is on and a kept season still misses aired episodes; anything else queues nothing. */
export const getAllMissingShown = (manage: boolean, showKept: boolean, seasons: { keep_up_to_date: boolean; in_library: number; episodes: number; not_out_yet?: number }[]) =>
	manage && showKept && seasons.some((s) => s.keep_up_to_date && s.in_library < s.episodes - (s.not_out_yet ?? 0));

/** The words when a search queued nothing: an off show needs turning on, an on show had nothing to look for. */
export const nothingQueuedKey = (showKept: boolean) => (showKept ? 'shows.page.nothingToSearch' : 'discover.titleLibrary.turnShowOnHint');

/** A search answer with an empty job list started nothing; an answer without a list is taken as started. */
export const searchQueued = (res: unknown) => {
	const ids = (res as { job_ids?: unknown } | null | undefined)?.job_ids;
	return ids === undefined || (Array.isArray(ids) && ids.length > 0);
};

type SeasonCount = { number?: number; keep_up_to_date: boolean; in_library: number; episodes: number; not_out_yet?: number; by_version?: object; in_no_version?: number };
const missesAired = (s: SeasonCount, narrowed: boolean) => s.number !== 0 && (narrowed && s.by_version ? (s.in_no_version ?? 0) > 0 : s.in_library < s.episodes - (s.not_out_yet ?? 0));

/** A show with more than one Version counts each episode once, whichever Version has it; null with one Version. */
export function anyVersionCounts(sh: ShowInfo): { held: number; lacking: number } | null {
	if (!sh.seasons?.some((s) => s.by_version)) return null;
	// The seasons the show's own counts take in: specials only when kept.
	const counted = sh.seasons.filter((s) => s.number !== 0 || s.keep_up_to_date);
	return { held: counted.reduce((n, s) => n + (s.in_any_version ?? 0), 0), lacking: counted.reduce((n, s) => n + (s.in_no_version ?? 0), 0) };
}

/** Whether an aired episode of the show still has no file: in any Version, with more than one. */
export const showLacksAired = (sh: ShowInfo) => {
	const every = anyVersionCounts(sh);
	return every ? every.lacking > 0 : sh.in_library < sh.episodes - (sh.not_out_yet ?? 0);
};

/** The title page's button reads "Get missing": a manager's show that is partly there and lacks an aired episode. */
export const showGetMissing = (manage: boolean, kind: string, sh?: ShowInfo | null) => manage && kind === 'have' && !!sh && showLacksAired(sh);

/** The failed downloads the show-wide state reports: none once every aired episode is in one of several Versions. */
export const showFailed = (sh: ShowInfo) => (anyVersionCounts(sh) && !showLacksAired(sh) ? 0 : (sh.failed ?? 0));

/** The words to show when a title's search started nothing, '' when a search or an import started. Only a show gets a hint:
 * an off show needs turning on, and an on show whose missing episodes are all in off seasons needs those seasons on (specials left out). */
export const emptySearchKey = (res: unknown, title?: { kind: string; keep_up_to_date?: boolean; show?: { seasons?: SeasonCount[] } }, narrowed = false) => {
	if (searchQueued(res) || (res as { imports_again?: number }).imports_again) return '';
	if (title?.kind !== 'show' || !title.keep_up_to_date) return nothingQueuedKey(title?.kind !== 'show' || !!title.keep_up_to_date);
	const seasons = title.show?.seasons ?? [];
	return seasons.some((s) => !s.keep_up_to_date && missesAired(s, narrowed)) && !seasons.some((s) => s.keep_up_to_date && missesAired(s, narrowed))
		? 'discover.titleLibrary.turnSeasonsOnHint'
		: 'shows.page.nothingToSearch';
};

// Up to six language codes from a file's media info (a list or a slash-separated string).
export const fileLangs = (v: unknown) => (Array.isArray(v) ? v : typeof v === 'string' && v ? v.split(/[\/,]/) : []).map((s) => String(s).trim().toUpperCase()).filter(Boolean).slice(0, 6);
// The day a file was added: month and day this year, else with its year.
export const addedOn = (iso?: string) => { if (!iso) return ''; const d = new Date(iso); return d.toLocaleDateString(appLocale(), { month: 'short', day: 'numeric', ...(d.getFullYear() !== new Date().getFullYear() ? { year: 'numeric' } : {}) }); };
// The last two parts of a folder path, to tell same-named library folders apart.
export const pathEnd = (p: string) => p.split(/[\\/]+/).filter(Boolean).slice(-2).join('/');

// Ready-made quality sets sit in the control (4K stays for second versions); every other set is in the Custom menu.
export const qOrder = ['Lite', 'Standard', 'Best'];
export const qHints = (): Record<string, string> => ({ Lite: t('discover.titleLibrary.hintLite'), Standard: t('discover.titleLibrary.hintStandard'), Best: t('discover.titleLibrary.hintBest'), '4K': t('discover.titleLibrary.hint4k') });

// A wish list's languages as short codes, each once.
export const subsCodes = (ws: { language: string }[]) => [...new Set(ws.map((w) => w.language.toUpperCase()))].join(', ');

// Get the missing episodes looks for every Version, so it stays on while any of them misses one.
export const anyMissing = (se: SeasonSummary, showKept = true) => [se, ...Object.values(se.by_version ?? {})].some((c) => c.missing > 0 || (showKept && !!c.file_missing_kept));

// What the status card says about the files, once: size, quality set, when it was added. Keep lives in Settings; year, runtime, network and language are in the hero.
export function titleFacts(o: TitleView, set?: PickRulesView) {
	const out: { k: string; icon: 'archive' | 'star' | 'clock'; v: string; title?: string }[] = [];
	if (o.size_bytes && o.size_bytes >= 10_000_000) out.push({ k: 'size', icon: 'archive', v: bytes(o.size_bytes) });
	if (o.pick_rules_name) out.push({ k: 'rules', icon: 'star', v: set ? editedName(set) : o.pick_rules_name });
	return out;
}

/** The season's finale: its highest episode number, leaving out dropped episodes and ones outside the chosen order; 0 for specials or a one-episode season. */
export function finaleEpisode(season: number, eps: Pick<SheetEpisode, 'episode' | 'dropped' | 'outside_order'>[]): number {
	const nums = eps.filter((x) => !x.dropped && !x.outside_order).map((x) => x.episode);
	return season > 0 && nums.length > 1 ? Math.max(...nums) : 0;
}

// A show's title-page button: "In library" once every listed episode is there
// (in any Version, with more than one), else how many of them are (#2358). A show
// with nothing listed yet and nothing there is missing, not in the library.
export function showOwnedWords(sh: ShowInfo): { kind: 'have' | 'missing'; label: string } {
	const listed = allEpisodes(sh);
	const every = anyVersionCounts(sh);
	const have = every ? every.held : sh.in_library;
	if (listed > 0 && have >= listed) return { kind: 'have', label: t('discover.titleOwned.inLibrary') };
	if (!listed && !have) return { kind: 'missing', label: t('discover.titleOwned.notDownloaded') };
	return { kind: have ? 'have' : 'missing', label: t('discover.titleOwned.episodesOf', { have, total: listed }) };
}
