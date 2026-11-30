// The Games module's records and calls (internal/games on the server).
import { api } from '#lib/core/api.ts';

export type GameState = 'wanted' | 'downloading' | 'have';
export type DownloadState = 'sent' | 'downloading' | 'placing' | 'placed' | 'failed';

export interface Platform {
	slug: string;
	label: string;
	folder: string;
	categories: number[];
}

export interface Found {
	source: 'igdb' | 'rawg';
	source_id: string;
	name: string;
	year?: number;
	released?: string;
	summary: string;
	cover_url: string;
	genres: string[];
	platforms: string[];
	kept?: Record<string, number>;
}

export interface GameDownload {
	id: number;
	game_id: number;
	downloader_id: number;
	release_name: string;
	protocol: string;
	size: number;
	state: DownloadState;
	progress: number;
	detail: string;
	sent_at: string;
	updated_at: string;
	finished_at?: string;
	downloader?: string;
}

export interface Game {
	id: number;
	source: 'igdb' | 'rawg';
	source_id: string;
	name: string;
	year?: number;
	released?: string;
	summary: string;
	cover_url: string;
	genres: string[];
	platforms: string[];
	platform: string;
	platform_label?: string;
	state: GameState;
	auto_search: boolean;
	folder: string;
	note: string;
	last_search_at?: string;
	created_at: string;
	updated_at: string;
	download?: GameDownload;
}

export interface GameRelease {
	id: number;
	game_id: number;
	source_id: number;
	source_name: string;
	name: string;
	info_url?: string;
	protocol: string;
	size: number;
	seeders?: number;
	peers?: number;
	published?: string;
	score: number;
	reasons: string[];
	refused?: string;
	turned_down: boolean;
	found_at: string;
}

export interface GameView extends Game {
	downloads: GameDownload[];
	releases: GameRelease[];
	searching: boolean;
}

export interface Outcome {
	releases: GameRelease[];
	skipped: string[];
	asked: number;
	answered: number;
	sent?: GameDownload;
	note: string;
}

export interface GamesSettings {
	folder: string;
	place: 'link' | 'copy' | 'move';
	category: string;
	auto_search: boolean;
	search_hours: number;
	platform: string;
	prefer: '' | 'torrent' | 'usenet';
	min_seeders: number;
	min_size_mb: number;
	max_size_gb: number;
	preferred_words: string[];
	blocked_words: string[];
	sources: number[];
	igdb_client_id: string;
	igdb_client_secret?: string;
	rawg_key?: string;
	igdb_client_secret_set: boolean;
	rawg_key_set: boolean;
	lookup: '' | 'igdb' | 'rawg';
}

/** The lowest score an automatic search sends (games.PickAt on the server). */
export const PICK_AT = 100;

export const gamesApi = {
	list: () => api.get<Game[]>('/games'),
	platforms: () => api.get<Platform[]>('/games/platforms'),
	lookup: (q: string) => api.get<Found[]>('/games/lookup?q=' + encodeURIComponent(q)),
	add: (f: Found, platform: string, searchNow: boolean) => api.post<Game>('/games', { source: f.source, source_id: f.source_id, platform, search_now: searchNow }),
	view: (id: number) => api.request<GameView>('/games/' + id),
	setAutoSearch: (id: number, on: boolean) => api.put<GameView>('/games/' + id, { auto_search: on }),
	remove: (id: number) => api.del('/games/' + id),
	search: (id: number, pick: boolean) => api.post<Outcome>('/games/' + id + '/search', { pick }),
	refresh: (id: number) => api.post<GameView>('/games/' + id + '/refresh'),
	lookAgain: (id: number) => api.post<GameView>('/games/' + id + '/look-again'),
	pick: (releaseID: number) => api.post<GameDownload>('/games/releases/' + releaseID + '/pick'),
	turnDown: (releaseID: number) => api.post<void>('/games/releases/' + releaseID + '/turn-down'),
	settings: () => api.get<GamesSettings>('/settings/games'),
	saveSettings: (s: GamesSettings) => api.put<GamesSettings>('/settings/games', s)
};
