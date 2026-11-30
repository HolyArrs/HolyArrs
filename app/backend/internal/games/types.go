package games

import "time"

// Game states. A game is looked for while it is wanted and has no copy.
const (
	StateWanted      = "wanted"
	StateDownloading = "downloading"
	StateHave        = "have"
)

// Game is one game kept for one platform.
type Game struct {
	ID int64 `json:"id"`
	// Source is where its details come from (igdb or rawg), SourceID its id there.
	Source   string `json:"source"`
	SourceID string `json:"source_id"`
	Name     string `json:"name"`
	Year     int    `json:"year,omitempty"`
	// Released is YYYY-MM-DD when known.
	Released  string   `json:"released,omitempty"`
	Summary   string   `json:"summary"`
	CoverURL  string   `json:"cover_url"`
	Genres    []string `json:"genres"`
	Platforms []string `json:"platforms"`
	// Platform is the one platform this copy is for.
	Platform   string `json:"platform"`
	State      string `json:"state"`
	AutoSearch bool   `json:"auto_search"`
	// Folder is where its files were placed; empty until then.
	Folder       string     `json:"folder"`
	Note         string     `json:"note"`
	LastSearchAt *time.Time `json:"last_search_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// Download states.
const (
	DLSent        = "sent"
	DLDownloading = "downloading"
	DLPlacing     = "placing"
	DLPlaced      = "placed"
	DLFailed      = "failed"
)

// Download is one Release sent to a Downloader for a game.
type Download struct {
	ID           int64      `json:"id"`
	GameID       int64      `json:"game_id"`
	DownloaderID int64      `json:"downloader_id"`
	ExternalID   string     `json:"-"`
	ReleaseName  string     `json:"release_name"`
	Protocol     string     `json:"protocol"`
	Size         int64      `json:"size"`
	State        string     `json:"state"`
	Progress     float64    `json:"progress"`
	Detail       string     `json:"detail"`
	SentAt       time.Time  `json:"sent_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
	// Downloader is its name, filled in for screens.
	Downloader string `json:"downloader,omitempty"`
}

// active says the Downloader still has work to do on it.
func (d Download) active() bool {
	return d.State == DLSent || d.State == DLDownloading || d.State == DLPlacing
}

// Release is one search result kept for a game, so a person can pick it.
type Release struct {
	ID         int64      `json:"id"`
	GameID     int64      `json:"game_id"`
	SourceID   int64      `json:"source_id"`
	SourceName string     `json:"source_name"`
	Name       string     `json:"name"`
	LinkRef    string     `json:"-"`
	InfoURL    string     `json:"info_url,omitempty"`
	Protocol   string     `json:"protocol"`
	Size       int64      `json:"size"`
	Seeders    *int       `json:"seeders,omitempty"`
	Peers      *int       `json:"peers,omitempty"`
	InfoHash   string     `json:"-"`
	Published  *time.Time `json:"published,omitempty"`
	Score      int        `json:"score"`
	Reasons    []string   `json:"reasons"`
	Refused    string     `json:"refused,omitempty"`
	TurnedDown bool       `json:"turned_down"`
	FoundAt    time.Time  `json:"found_at"`
}

// Found is one game a lookup on IGDB or RAWG answered, not yet kept.
type Found struct {
	Source    string   `json:"source"`
	SourceID  string   `json:"source_id"`
	Name      string   `json:"name"`
	Year      int      `json:"year,omitempty"`
	Released  string   `json:"released,omitempty"`
	Summary   string   `json:"summary"`
	CoverURL  string   `json:"cover_url"`
	Genres    []string `json:"genres"`
	Platforms []string `json:"platforms"`
	// Kept lists the platforms this game is already kept for, by game id.
	Kept map[string]int64 `json:"kept,omitempty"`
}
