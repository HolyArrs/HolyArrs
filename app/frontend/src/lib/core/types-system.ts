// API keys, the update check, hides, health checks and books (split from types.ts for its size cap).
import type { AskBrief } from './types.ts';

export interface ApiKey {
	id: number;
	label: string;
	hint: string;
	created_at: string;
	last_used_at?: string;
	scopes?: string[];
	mcp_groups?: string[];
	// The key's person, when it is not the caller's own (the owner's full list).
	owner?: string;
}

export interface UpdateInfo {
	on: boolean;
	feed: string;
	checked_at?: string;
	latest?: string;
	newer: boolean;
	link?: string;
	no_release?: boolean;
	problem?: string;
	/** HOLYARRS_OFFLINE is on: no update check, whatever the setting. */
	offline?: boolean;
	/** What calls HolyArrs's own servers now: on, off, or offline (off because of offline mode). */
	outside?: { offline: boolean; metadata: OutsideState; addon_updates: OutsideState; update_check: OutsideState };
	version: string;
}

export type OutsideState = 'on' | 'off' | 'offline';

/** One hide from GET /api/v1/hidden: a title (tmdb_id, name) or a genre, for everyone (user_id 0) or one person. */
export interface Hide {
	id: number;
	kind: 'movie' | 'show';
	tmdb_id?: string;
	genre?: string;
	name?: string;
	user_id: number;
	created_at: string;
}

export interface HealthCheck {
	id: number;
	key: string;
	kind: 'library_folder' | 'disk_space' | 'source' | 'downloader' | 'backups' | 'update' | 'config_disk' | 'config_folder' | 'waiting_downloads' | 'clear_waiting' | 'save_folder' | 'no_downloader' | 'same_downloader' | 'unconfirmed_send' | 'people_check' | 'plugin_import_check';
	subject: string;
	state: 'ok' | 'warning' | 'error';
	message: string;
	since: string;
	checked_at: string;
	confirmed?: 'ok' | 'warning' | 'error';
}

// Calendar answers.
export interface CalendarEntry {
	title_id: number;
	name: string;
	year?: number;
	kind: 'cinema' | 'digital' | 'physical' | 'episode' | 'album' | 'ebook' | 'audiobook';
	date: string;
	book_id?: string;
	version_id?: number;
	authors?: string[];
	part_id?: number;
	album?: string;
	album_type?: string;
	tracks?: number;
	have?: number;
	item_id?: number;
	season?: number;
	episode?: number;
	episode_name?: string;
	tmdb?: string;
	air_day?: string;
	timed?: boolean;
	runtime?: number;
	network?: string;
	/** An episode: the episodes its season lists, and how many are in the Library. */
	season_total?: number;
	season_have?: number;
	season_last?: number;
	state?: string;
	keep_up_to_date?: boolean;
	versions?: { label: string; state: string }[];
	poster?: string;
	backdrop?: string;
	still?: string;
	genres?: string[];
	directors?: string[];
	cast?: string[];
	collection?: string;
	studio?: string;
	cinema_date?: string;
	digital_date?: string;
	physical_date?: string;
	home_date?: string;
	length_min?: number;
	nth?: number;
	following?: boolean;
	followers?: CalendarFollower[];
	followers_hidden?: number;
}

export interface CalendarFollower {
	id: number;
	name: string;
	avatar?: string;
	me?: boolean;
}

export interface LastSearch {
	at?: string;
	failed: boolean;
	found: number;
	dropped: number;
	dropped_sources?: string[];
}

// What a title and a Version of it say more when it is a book.
export type BookForm = 'ebook' | 'audiobook';

export interface BookInfo {
	authors: { id: number; name: string; sort_name: string }[];
	/** The main book series: position is the number as written, order sorts by it. */
	series?: { id: number; name: string; position: string; order?: number };
	narrators: string[];
	length_ms?: number;
}

export interface BookTitle {
	book?: BookInfo;
}

export interface BookVersion {
	/** What a book's Version holds. */
	book_format?: BookForm;
}

/** GET /titles/{id}/book: a book's copies with their files, and the editions there are to pick from. */
export interface BookPageView {
	copies: BookCopy[];
	editions: BookEdition[];
	asks?: Record<string, AskBrief>;
	match_note?: string;
}

/** GET /books/details/{id}: one book from metadata with owned forms and open asks. */
export interface BookDetailsView {
	id: string;
	book_id: string;
	source?: string;
	title: string;
	subtitle?: string;
	overview?: string;
	language?: string;
	published?: string;
	authors: { id: string; name: string }[];
	series: { id: string; name: string; position?: string; main?: boolean }[];
	genres?: string[];
	cover?: string;
	has_ebook?: boolean;
	has_audiobook?: boolean;
	length_ms?: number;
	narrators?: string[];
	title_id?: number;
	owned_formats: BookForm[];
	asks?: Record<string, AskBrief>;
}

export interface BookCopy {
	version_id: number;
	format: BookForm;
	/** The edition picked for this copy; missing takes any. */
	picked_id?: number;
	/** The edition whose narrators and length stand for this copy. */
	shown_id?: number;
	out_at?: string;
	out_precision?: 'day' | 'month' | 'year';
	/** The parts of an audiobook in order. name is missing for who may not see where files are. */
	files: { id: number; name?: string; type: string; part?: number; length_ms?: number; size: number; state: string }[];
	/** What is unsure about the parts, such as part_missing. detail is missing for who may not see where files are. */
	doubts?: { kind: string; detail?: string }[];
}

export interface BookEdition {
	id: number;
	format: BookForm;
	name: string;
	language?: string;
	out_at?: string;
	out_precision?: 'day' | 'month' | 'year';
	narrators: string[];
	length_ms?: number;
	abridged?: boolean;
	production?: string;
	isbns: string[];
	/** The metadata server no longer lists it. */
	dropped?: boolean;
}

/** GET /titles/{id}/book/shelves: other books of its book series and by its first author. */
export interface BookShelvesView {
	series?: BookShelf;
	author?: BookShelf;
	library_only?: boolean;
	source_note?: string;
}

export interface BookShelf {
	name: string;
	books: { id: string; name: string; year?: number; position?: string; poster?: string; title_id?: number; forms: { format: BookForm; here: boolean }[] }[];
}

/** GET /books/authors/{id} and /books/series/{id}: an author or a book series with its books in order. */
export interface BookSetView {
	/** holyarrs:<id>, or a number of one only the Library knows. */
	id: string;
	name: string;
	overview?: string;
	picture?: string;
	/** Who wrote a book series. */
	authors?: { id?: string; name: string }[];
	/** An author's book series, the books in none last and without a name. */
	groups: { id?: string; name: string; books: BookSetBook[] }[];
	/** Books the metadata server lists beside these. */
	more?: number;
	library_only?: boolean;
	source_note?: string;
}

export interface BookSetBook {
	id: string;
	name: string;
	year?: number;
	position?: string;
	poster?: string;
	/** Only while the book is not out yet. */
	out_at?: string;
	out_precision?: BookCopy['out_precision'];
	/** The forms the metadata server knows. */
	forms: BookForm[];
	title_id?: number;
	keep_up_to_date?: boolean;
	copies: BookSetCopy[];
}

export interface BookSetCopy {
	format: BookForm;
	label: string;
	state: 'here' | 'missing' | 'soon';
	out_at?: string;
	out_precision?: BookCopy['out_precision'];
	type?: string;
	parts?: number;
	size?: number;
	length_ms?: number;
	narrators: string[];
}
