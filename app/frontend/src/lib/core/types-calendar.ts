// Shapes of the Calendar answers.

export interface CalendarEntry {
	title_id: number;
	name: string;
	year?: number;
	kind: 'cinema' | 'digital' | 'physical' | 'episode' | 'album';
	date: string;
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
