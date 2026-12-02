package store

// User is an account on this box.
type User struct {
	ID           int64  `json:"id"`
	Email        string `json:"email"`
	Name         string `json:"name"`
	PasswordHash string `json:"-"`
	Role         string `json:"role"` // admin | member
	CreatedAt    string `json:"created_at"`
}

// APIToken is a personal access token (hash stored, plaintext shown once).
type APIToken struct {
	ID         int64   `json:"id"`
	UserID     int64   `json:"user_id"`
	Name       string  `json:"name"`
	Prefix     string  `json:"prefix"`
	LastUsedAt *string `json:"last_used_at"`
	CreatedAt  string  `json:"created_at"`
}

// Settings are the box-wide values plus one person's preferences. Insights
// reaches the other apps only through Pocket Core links, so there are no
// URLs or tokens here.
type Settings struct {
	Title         string `json:"title"`
	SetupComplete bool   `json:"setup_complete"`

	DateFormat string `json:"date_format"`
	TimeFormat string `json:"time_format"`
	WeekStart  int    `json:"week_start"` // 1 = Monday, 7 = Sunday

	// Pull every connected app each night (spread over the pull window).
	NightlyPull bool `json:"nightly_pull"`

	// Car costs: which Money categories count as car costs. Empty = every
	// category whose name (or whose parent's name) says car or fuel.
	CarCategories []int64 `json:"car_categories"`

	// Unusual spending: categories and payees the person said are never
	// unusual (a catch-all, taxes, money to family).
	UnusualSkipCategories []string `json:"unusual_skip_categories"`
	UnusualSkipPayees     []string `json:"unusual_skip_payees"`

	// Notices (a failed check, a link switched off) also go here.
	NotifyURL    string `json:"notify_url"`
	NotifyFormat string `json:"notify_format"` // apprise | ntfy | json
}
