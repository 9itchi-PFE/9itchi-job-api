package api

// AlertsResponse counts the alerts raised by one call, and those that could not be raised (they are tried again at
// the next call).
type AlertsResponse struct {
	Sent   int `json:"sent"`
	Failed int `json:"failed"`
}
