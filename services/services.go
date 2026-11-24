package services

import (
	"9itchi-job-api/pkg/account"
	"9itchi-job-api/pkg/ai"
	"9itchi-job-api/repositories"
	"9itchi-job-api/utils"
)

// Services holds service implementations and the peer clients they call.
type Services struct {
	Job         JobService
	Preferences PreferencesService
	Clients     *Clients
}

// Clients holds one HTTP client per peer service (singletons, 50s timeout).
type Clients struct {
	Ai      *ai.Client
	Account *account.Client
}

func InitServices(config utils.AppConfig, repos *repositories.Repositories) *Services {
	return &Services{
		Job:         NewJobService(repos.Job),
		Preferences: NewPreferencesService(repos.Prefs, repos.Job),
		Clients: &Clients{
			Ai:      ai.New(config.AiAPIURL, config.InternalAPIKey),
			Account: account.New(config.AccountAPIURL, config.InternalAPIKey),
		},
	}
}
