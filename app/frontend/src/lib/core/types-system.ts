// API keys, the update check, hides and health checks (split from types.ts for its size cap).

export interface ApiKey {
	id: number;
	label: string;
	hint: string;
	created_at: string;
	last_used_at?: string;
	scopes?: string[];
	mcp_groups?: string[];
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
	version: string;
}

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
	kind: 'library_folder' | 'disk_space' | 'source' | 'downloader' | 'backups' | 'update' | 'config_disk' | 'config_folder' | 'waiting_downloads' | 'clear_waiting' | 'save_folder' | 'no_downloader' | 'same_downloader' | 'people_check' | 'plugin_import_check';
	subject: string;
	state: 'ok' | 'warning' | 'error';
	message: string;
	since: string;
	checked_at: string;
	confirmed?: 'ok' | 'warning' | 'error';
}
