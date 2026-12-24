package qbt

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"sync"
	"time"
)

const (
	StatusConnected    = "connected"
	StatusUnauthorized = "unauthorized"
	StatusUnaccessible = "unaccessible"
	StatusInitializing = "initializing"
	StatusPending      = "pending"
	StatusError        = "error"
)

// ConnectionStatus represents the detailed connection state of the client
type ConnectionStatus struct {
	Status    string    `json:"status"`
	ErrorCode ErrorCode `json:"error_code,omitempty"`
	Message   string    `json:"message,omitempty"`
	Permanent bool      `json:"permanent,omitempty"`
}

// Client is a high-level qBittorrent API client with cookie cache and retries.
type Client struct {
	mu              sync.RWMutex
	config          Config
	client          *http.Client
	MaxLoginRetries int
	RetryDelay      time.Duration

	// Internal enhancements for cookies and retries
	cookieCache   *CookieCache
	retryConfig   *RetryConfig
	lastLoginTime time.Time
	cookieValid   bool
	cookieValidMu sync.RWMutex
	status        string

	// Error tracking for detailed status
	lastError    *ClientError
	lastErrorMu  sync.RWMutex
	authFailed   bool // Permanent flag - stops operations until reset
	authFailedMu sync.RWMutex

	// Consecutive login failure counter (threshold before authFailed is set)
	loginFailCount   int
	loginFailCountMu sync.Mutex

	// Lifecycle control for background goroutines (e.g. cookie cleanup)
	stopOnce sync.Once
	stopCh   chan struct{}

	// ctx is the client's lifecycle context. Every outgoing request derives
	// its context from this one, so Cancel() aborts in-flight requests
	// immediately (e.g. when the worker is deleted or its credentials
	// change mid-request).
	ctx    context.Context
	cancel context.CancelFunc
}

// Config contains runtime client settings and credentials.
type Config struct {
	BaseURL         string
	Username        string
	Password        string
	jar             *cookiejar.Jar
	RequestTimeout  time.Duration
	MaxRetries      int
	RetryBackoff    time.Duration
	MaxLoginRetries int  // Max consecutive auth failures before permanent lockout (default: 5)
	Debug           bool // Enable debug logging for session management
}

// CookieCache stores session cookies to reduce validation requests.
type CookieCache struct {
	mu         sync.RWMutex
	cookies    map[string]*http.Cookie
	expiryTime time.Time
	lastUsed   time.Time
}

// RetryConfig configures retry behavior and backoff parameters.
type RetryConfig struct {
	MaxRetries     int
	BaseDelay      time.Duration
	MaxDelay       time.Duration
	BackoffFactor  float64
	RetryableCodes []int
}

// ListOptions filters listing endpoints.
type ListOptions struct {
	Category string
}

// ListFilter is deprecated; use ListOptions instead.
type ListFilter struct {
	Category string
}

// TorrentConfig configures new torrent creation.
type TorrentConfig struct {
	MagnetURI    string
	Directory    string
	Category     string
	Paused       bool
	SkipChecking bool
}

// TorrentFileConfig configures adding a torrent from a .torrent file's raw bytes.
type TorrentFileConfig struct {
	FileName     string
	FileData     []byte
	Directory    string
	Category     string
	Paused       bool
	SkipChecking bool
}

// TorrentResponse is a subset of torrent info returned by qBittorrent.
type TorrentResponse struct {
	AddedOn                  int                `json:"added_on"`
	Category                 string             `json:"category"`
	Completed                *int64             `json:"completed"` // Completed content bytes; nil when the server omits the field.
	CompletionOn             int64              `json:"completion_on"`
	Dlspeed                  int                `json:"dlspeed"`
	Downloaded               int                `json:"downloaded"`
	Eta                      int                `json:"eta"`
	ForceStart               bool               `json:"force_start"`
	Hash                     string             `json:"hash"`
	InfoHashV1               string             `json:"infohash_v1"`
	InfoHashV2               string             `json:"infohash_v2"`
	MagnetURI                string             `json:"magnet_uri"`
	MagnetLink               *MagnetLink        `json:"magnet_link"`
	Name                     string             `json:"name"`
	NumComplete              int                `json:"num_complete"`
	NumIncomplete            int                `json:"num_incomplete"`
	NumLeechs                int                `json:"num_leechs"`
	NumSeeds                 int                `json:"num_seeds"`
	Popularity               float64            `json:"popularity"`
	Priority                 int                `json:"priority"`
	Progress                 float64            `json:"progress"`
	Ratio                    float64            `json:"ratio"`
	SavePath                 string             `json:"save_path"`
	SeqDl                    bool               `json:"seq_dl"`
	Size                     int                `json:"size"`
	State                    string             `json:"state"`
	SuperSeeding             bool               `json:"super_seeding"`
	SeedingTime              *int64             `json:"seeding_time,omitempty"`  // Seconds
	LastActivity             *int64             `json:"last_activity,omitempty"` // Unix seconds
	LastSeenComplete         *int64             `json:"seen_complete,omitempty"` // Unix seconds
	Upspeed                  int                `json:"upspeed"`
	Uploaded                 int                `json:"uploaded"`
	Tags                     string             `json:"tags"`
	RatioLimit               float64            `json:"ratio_limit"`                 // Ratio limit (-2 = use global, -1 = no limit)
	MaxRatio                 float64            `json:"max_ratio"`                   // Max ratio (alternative field name)
	SeedingTimeLimit         int                `json:"seeding_time_limit"`          // Seeding time limit in minutes
	MaxSeedingTime           int                `json:"max_seeding_time"`            // Max seeding time (alternative field name)
	InactiveSeedingTimeLimit int                `json:"inactive_seeding_time_limit"` // Inactive seeding time limit in minutes
	ShareLimits              TorrentShareLimits `json:"-"`                           // Local limits with field presence preserved
	// Private is "private" in WebAPI 5.1 and later and IsPrivate is "isPrivate"
	// in the 5.0 documentation. Both stay nil when qBittorrent does not report
	// the flag; use IsPrivateTorrent to read them.
	Private   *bool `json:"private,omitempty"`
	IsPrivate *bool `json:"isPrivate,omitempty"`
}

// IsPrivateTorrent reports whether the torrent is private. known is false when
// qBittorrent did not report the flag, so callers can treat "unknown" as
// private when a wrong guess would leak a private torrent.
func (t *TorrentResponse) IsPrivateTorrent() (private, known bool) {
	switch {
	case t.Private != nil:
		return *t.Private, true
	case t.IsPrivate != nil:
		return *t.IsPrivate, true
	default:
		return false, false
	}
}

// TorrentShareLimits preserves the difference between a missing limit and an
// explicit zero. Time limits are in minutes. -2 inherits and -1 is unlimited.
type TorrentShareLimits struct {
	Ratio               *float64 `json:"ratio_limit"`
	SeedingTime         *int     `json:"seeding_time_limit"`
	InactiveSeedingTime *int     `json:"inactive_seeding_time_limit"`
}

// MainDataResponse represents a subset of sync/maindata response.
type MainDataResponse struct {
	ServerState MainDataServerStateResponse `json:"server_state"`
}

// MainDataServerStateResponse contains server metrics.
type MainDataServerStateResponse struct {
	FreeSpaceOnDisk       int    `json:"free_space_on_disk"`
	AllTimeDownloaded     int    `json:"alltime_dl"`
	AllTimeUploaded       int    `json:"alltime_ul"`
	ConnectionStatus      string `json:"connection_status"`
	DHTNodes              *int   `json:"dht_nodes,omitempty"`
	GlobalRatio           string `json:"global_ratio"`
	LastExternalAddressV4 string `json:"last_external_address_v4"`
	LastExternalAddressV6 string `json:"last_external_address_v6"`
}

// DiagnosticSettings is the subset of preferences used to diagnose seeding
// and connectivity. A nil pointer means the Web API omitted the preference.
type DiagnosticSettings struct {
	ListenPort                    *int     `json:"listen_port"`
	MaxRatioEnabled               *bool    `json:"max_ratio_enabled"`
	MaxRatio                      *float64 `json:"max_ratio"`
	MaxSeedingTimeEnabled         *bool    `json:"max_seeding_time_enabled"`
	MaxSeedingTime                *int     `json:"max_seeding_time"`
	MaxInactiveSeedingTimeEnabled *bool    `json:"max_inactive_seeding_time_enabled"`
	MaxInactiveSeedingTime        *int     `json:"max_inactive_seeding_time"`
}

// TransferInfoResponse represents global transfer information.
type TransferInfoResponse struct {
	DlInfoSpeed      int    `json:"dl_info_speed"`
	DlInfoData       int    `json:"dl_info_data"`
	UpInfoSpeed      int    `json:"up_info_speed"`
	UpInfoData       int    `json:"up_info_data"`
	DlRateLimit      int    `json:"dl_rate_limit"`
	UpRateLimit      int    `json:"up_rate_limit"`
	DhtNodes         int    `json:"dht_nodes"`
	ConnectionStatus string `json:"connection_status"`
}

type BuildInfoResponse struct {
	DlInfoSpeed      int    `json:"dl_info_speed"`
	DlInfoData       int    `json:"dl_info_data"`
	UpInfoSpeed      int    `json:"up_info_speed"`
	UpInfoData       int    `json:"up_info_data"`
	DlRateLimit      int    `json:"dl_rate_limit"`
	UpRateLimit      int    `json:"up_rate_limit"`
	DhtNodes         int    `json:"dht_nodes"`
	ConnectionStatus string `json:"connection_status"`
}

// MagnetLink represents the data extracted from a magnet link
type MagnetLink struct {
	Hash             string   `json:"hash"`              // Hash of the torrent (btih)
	DisplayName      string   `json:"display_name"`      // File/torrent name (dn)
	Trackers         []string `json:"trackers"`          // List of trackers (tr)
	ExactLength      string   `json:"exact_length"`      // Exact length (xl)
	ExactSource      string   `json:"exact_source"`      // Exact source (xs)
	Keywords         string   `json:"keywords"`          // Keywords (kt)
	AcceptableSource string   `json:"acceptable_source"` // Acceptable source (as)
}

// TorrentFile represents a file within a torrent
type TorrentFile struct {
	Index        int     `json:"index"`        // File index, used by SetFilePriority
	Name         string  `json:"name"`         // File name
	Size         int64   `json:"size"`         // File size in bytes
	Progress     float64 `json:"progress"`     // Download progress (0.0 to 1.0)
	Priority     int     `json:"priority"`     // File priority
	IsSeed       bool    `json:"is_seed"`      // Whether the file is seeded
	PieceRange   [2]int  `json:"piece_range"`  // Piece range [start, end]
	Availability float64 `json:"availability"` // File availability (0.0 to 1.0)
}

// TorrentProperties represents detailed properties of a torrent
type TorrentProperties struct {
	SavePath                 string  `json:"save_path"`                   // Save path
	CreationDate             int64   `json:"creation_date"`               // Creation date
	PieceSize                int64   `json:"piece_size"`                  // Piece size
	Comment                  string  `json:"comment"`                     // Comment
	TotalWasted              int64   `json:"total_wasted"`                // Total wasted
	TotalUploaded            int64   `json:"total_uploaded"`              // Total uploaded
	TotalDownloaded          int64   `json:"total_downloaded"`            // Total downloaded
	UpLimit                  int     `json:"up_limit"`                    // Upload limit
	DlLimit                  int     `json:"dl_limit"`                    // Download limit
	TimeElapsed              int     `json:"time_elapsed"`                // Time elapsed
	SeedingTime              int     `json:"seeding_time"`                // Seeding time
	NbConnections            int     `json:"nb_connections"`              // Number of connections
	NbConnectionsLimit       int     `json:"nb_connections_limit"`        // Number of connections limit
	ShareRatio               float64 `json:"share_ratio"`                 // Share ratio
	AdditionDate             int64   `json:"addition_date"`               // Addition date
	CompletionDate           int64   `json:"completion_date"`             // Completion date
	CreatedBy                string  `json:"created_by"`                  // Created by
	DlSpeedAvg               int     `json:"dl_speed_avg"`                // Download speed average
	DlSpeed                  int     `json:"dl_speed"`                    // Download speed
	Eta                      int     `json:"eta"`                         // ETA
	LastSeen                 int     `json:"last_seen"`                   // Last seen
	Peers                    int     `json:"peers"`                       // Peers
	PeersTotal               int     `json:"peers_total"`                 // Total peers
	PiecesHave               int     `json:"pieces_have"`                 // Pieces have
	PiecesNum                int     `json:"pieces_num"`                  // Total pieces
	Reannounce               int     `json:"reannounce"`                  // Reannounce
	Seeds                    int     `json:"seeds"`                       // Seeds
	SeedsTotal               int     `json:"seeds_total"`                 // Total seeds
	ShareLimit               int     `json:"share_limit"`                 // Share limit (deprecated, use specific limits below)
	RatioLimit               float64 `json:"ratio_limit"`                 // Ratio limit (-2 = use global, -1 = no limit)
	MaxRatio                 float64 `json:"max_ratio"`                   // Max ratio (alternative field name, same as ratio_limit)
	SeedingTimeLimit         int     `json:"seeding_time_limit"`          // Seeding time limit in minutes (-2 = use global, -1 = no limit)
	MaxSeedingTime           int     `json:"max_seeding_time"`            // Max seeding time (alternative field name, same as seeding_time_limit)
	InactiveSeedingTimeLimit int     `json:"inactive_seeding_time_limit"` // Inactive seeding time limit in minutes (-2 = use global, -1 = no limit)
	UpSpeedAvg               int     `json:"up_speed_avg"`                // Upload speed average
	UpSpeed                  int     `json:"up_speed"`                    // Upload speed
}

// ===== STRUCTURES FOR SEEDBOX FUNCTIONALITIES =====

// TorrentTracker represents tracker information
type TorrentTracker struct {
	URL           string `json:"url"`            // Tracker URL
	Status        int    `json:"status"`         // Tracker status
	Tier          int    `json:"tier"`           // Tracker tier
	NumPeers      int    `json:"num_peers"`      // Number of peers
	NumSeeds      int    `json:"num_seeds"`      // Number of seeds
	NumLeeches    int    `json:"num_leeches"`    // Number of leeches
	NumDownloaded int    `json:"num_downloaded"` // Number of downloads
	Msg           string `json:"msg"`            // Tracker message
}

// TorrentPeer represents peer information
type TorrentPeer struct {
	IP            string  `json:"ip"`           // Peer IP address
	Port          int     `json:"port"`         // Peer port
	Client        string  `json:"client"`       // Client name
	Flags         string  `json:"flags"`        // Peer flags
	FlagsDesc     string  `json:"flags_desc"`   // Flags description
	Connection    string  `json:"connection"`   // Connection type
	Country       string  `json:"country"`      // Country code
	CountryCode   string  `json:"country_code"` // Country code
	Downloaded    int64   `json:"downloaded"`   // Downloaded bytes
	DownloadSpeed int     `json:"dl_speed"`     // Download speed
	Files         string  `json:"files"`        // Files
	Progress      float64 `json:"progress"`     // Progress (0.0 to 1.0)
	Relevance     float64 `json:"relevance"`    // Relevance (0.0-1.0)
	Uploaded      int64   `json:"uploaded"`     // Uploaded bytes
	UploadSpeed   int     `json:"up_speed"`     // Upload speed
}

// GlobalSettings represents qBittorrent global settings
type GlobalSettings struct {
	Locale                             string  `json:"locale"`                                 // Interface language
	CreateSubfolderEnabled             bool    `json:"create_subfolder_enabled"`               // Create subfolder
	StartPausedEnabled                 bool    `json:"start_paused_enabled"`                   // Start paused
	AutoDeleteMode                     int     `json:"auto_delete_mode"`                       // Auto delete mode
	SavePath                           string  `json:"save_path"`                              // Default save path
	MaxRatioEnabled                    bool    `json:"max_ratio_enabled"`                      // Max ratio enabled
	MaxRatio                           float64 `json:"max_ratio"`                              // Max ratio
	MaxRatioAct                        int     `json:"max_ratio_act"`                          // Max ratio action
	ListenPort                         int     `json:"listen_port"`                            // Listen port
	MaxActiveTorrents                  int     `json:"max_active_torrents"`                    // Max active torrents
	MaxActiveDownloads                 int     `json:"max_active_downloads"`                   // Max active downloads
	MaxActiveUploads                   int     `json:"max_active_uploads"`                     // Max active uploads
	MaxActiveCheckingTorrents          int     `json:"max_active_checking_torrents"`           // Max active checking torrents
	AlternativeGlobalSpeedLimit        int     `json:"alternative_global_speed_limit"`         // Alternative global speed limit
	AlternativeGlobalSpeedLimitEnabled bool    `json:"alternative_global_speed_limit_enabled"` // Alternative global speed limit enabled
	GlobalSpeedLimit                   int     `json:"global_speed_limit"`                     // Global speed limit
	GlobalSpeedLimitEnabled            bool    `json:"global_speed_limit_enabled"`             // Global speed limit enabled
	AltGlobalSpeedLimit                int     `json:"alt_global_speed_limit"`                 // Alt global speed limit
	AltGlobalSpeedLimitEnabled         bool    `json:"alt_global_speed_limit_enabled"`         // Alt global speed limit enabled
	GlobalDLSpeedLimit                 int     `json:"global_dl_speed_limit"`                  // Global download speed limit
	GlobalDLSpeedLimitEnabled          bool    `json:"global_dl_speed_limit_enabled"`          // Global download speed limit enabled
	GlobalUPSpeedLimit                 int     `json:"global_up_speed_limit"`                  // Global upload speed limit
	GlobalUPSpeedLimitEnabled          bool    `json:"global_up_speed_limit_enabled"`          // Global upload speed limit enabled
}

// Category represents a torrent category
type Category struct {
	Name     string `json:"name"`     // Category name
	SavePath string `json:"savePath"` // Save path for this category
}

// LogEntry represents a log entry
type LogEntry struct {
	ID        int    `json:"id"`        // Log entry ID
	Message   string `json:"message"`   // Log message
	Timestamp int64  `json:"timestamp"` // Timestamp
	Type      int    `json:"type"`      // Log type (normal=1, info=2, warning=4, critical=8)
}

// PeerLogEntry represents a peer log entry
type PeerLogEntry struct {
	ID        int    `json:"id"`        // Log entry ID
	IP        string `json:"ip"`        // IP address
	Timestamp int64  `json:"timestamp"` // Timestamp
	Blocked   bool   `json:"blocked"`   // Whether the peer was blocked
	Reason    string `json:"reason"`    // Reason for blocking
}

// NetworkInfo represents network information
type NetworkInfo struct {
	ConnectionStatus string `json:"connection_status"` // Connection status
	DhtNodes         int    `json:"dht_nodes"`         // DHT nodes
	DlInfoData       int64  `json:"dl_info_data"`      // Downloaded data
	DlInfoSpeed      int    `json:"dl_info_speed"`     // Download speed
	DlRateLimit      int    `json:"dl_rate_limit"`     // Download rate limit
	UpInfoData       int64  `json:"up_info_data"`      // Uploaded data
	UpInfoSpeed      int    `json:"up_info_speed"`     // Upload speed
	UpRateLimit      int    `json:"up_rate_limit"`     // Upload rate limit
}

// RSSFeed represents an RSS feed
type RSSFeed struct {
	URL       string       `json:"url"`       // Feed URL
	Title     string       `json:"title"`     // Feed title
	LastBuild string       `json:"lastBuild"` // Last build date
	IsLoading bool         `json:"isLoading"` // Is loading
	HasError  bool         `json:"hasError"`  // Has error
	Articles  []RSSArticle `json:"articles"`  // Articles
}

// RSSRule represents an RSS auto-downloading rule definition
type RSSRule struct {
	Enabled                   bool     `json:"enabled"`                        // Whether the rule is enabled
	MustContain               string   `json:"mustContain"`                    // The substring that the torrent name must contain
	MustNotContain            string   `json:"mustNotContain"`                 // The substring that the torrent name must not contain
	UseRegex                  bool     `json:"useRegex"`                       // Whether mustContain/mustNotContain are treated as regular expressions
	EpisodeFilter             string   `json:"episodeFilter"`                  // Episode filter definition
	SmartFilter               bool     `json:"smartFilter"`                    // Whether smart episode filter is enabled
	PreviouslyMatchedEpisodes []string `json:"previouslyMatchedEpisodes"`      // Episodes already matched by this rule
	AffectedFeeds             []string `json:"affectedFeeds"`                  // Feed URLs this rule applies to
	IgnoreDays                int      `json:"ignoreDays"`                     // Number of days to ignore already matched episodes
	LastMatch                 string   `json:"lastMatch"`                      // Date/time the rule last matched
	AddPaused                 bool     `json:"addPaused"`                      // Whether matched torrents are added paused
	AssignedCategory          string   `json:"assignedCategory"`               // Category assigned to matched torrents
	SavePath                  string   `json:"savePath"`                       // Save path for matched torrents
	TorrentContentLayout      string   `json:"torrentContentLayout,omitempty"` // Content layout for matched torrents
}

// RSSArticle represents an RSS article
type RSSArticle struct {
	ID          string `json:"id"`          // Article ID
	Title       string `json:"title"`       // Article title
	Summary     string `json:"summary"`     // Article summary
	Link        string `json:"link"`        // Article link
	IsRead      bool   `json:"isRead"`      // Is read
	Date        string `json:"date"`        // Article date
	Description string `json:"description"` // Article description
	TorrentURL  string `json:"torrentURL"`  // Torrent URL
	Size        int64  `json:"size"`        // File size
}
