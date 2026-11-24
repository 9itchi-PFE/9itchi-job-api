package api

import "time"

// Topic codes of screen 1.3 « Quel type de sujet ? ».
var Topics = []string{"embedded", "web", "mobile", "data", "cloud", "security", "networks"}

// Place codes besides city or country names: remote work, or anywhere.
const (
	PlaceRemote   = "remote"
	PlaceAnywhere = "anywhere"
)

// Preferences is the body of PUT /preferences and POST /preferences/preview, and the answer of GET /preferences.
// An empty list or a null field is a question not answered yet.
type Preferences struct {
	Topics     []string `json:"topics" binding:"max=10,dive,max=60"`
	Skills     []string `json:"skills" binding:"max=30,dive,max=50"`
	Places     []string `json:"places" binding:"max=10,dive,max=60"`
	WorkModes  []string `json:"work_modes" binding:"max=3,dive,oneof=on_site hybrid remote"`
	StartMonth *string  `json:"start_month" binding:"omitempty,datetime=2006-01"`
	// Durations are internship lengths in months (1 to 12); an offer passes when it matches any of them.
	Durations []int `json:"durations" binding:"max=12,dive,min=1,max=12"`
}

// PreferencesResponse adds what the server knows: when it was saved and how many questions are left.
type PreferencesResponse struct {
	Preferences
	Unanswered int        `json:"unanswered"`
	UpdatedAt  *time.Time `json:"updated_at"`
}

// PreferencesPreview is how many open offers fit the choices (« 43 offres pour toi »).
type PreferencesPreview struct {
	Count      int `json:"count"`
	Unanswered int `json:"unanswered"`
}
