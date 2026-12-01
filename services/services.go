package services

import (
	"9itchi-job-api/core"
	"9itchi-job-api/core/feeds"
	"9itchi-job-api/core/logos"
	"9itchi-job-api/pkg/account"
	"9itchi-job-api/pkg/ai"
	"9itchi-job-api/pkg/payments"
	"9itchi-job-api/pkg/statistics"
	"9itchi-job-api/repositories"
	"9itchi-job-api/utils"
)

// Services holds service implementations and the peer clients they call.
type Services struct {
	// Erase removes what this service keeps about a deleted account.
	Erase EraseService
	Job   JobService
	// BookPreview draws the book page of a public offer, too small to read.
	BookPreview   BookPreviewService
	Preferences   PreferencesService
	Book          BookService
	Collect       CollectService
	Review        ReviewService
	BookAdmin     BookAdminService
	AutoPublish   AutoPublishService
	Alert         AlertService
	Logo          LogoService
	LogoFinder    LogoFinderService
	OfferRead     OfferReadService
	CompanySearch CompanySearchService
	Clients       *Clients
}

// Clients holds one HTTP client per peer service (singletons, 50s timeout).
type Clients struct {
	Ai      *ai.Client
	Account *account.Client
	// Payments is nil when PAYMENTS_API_URL is empty (no app section closed).
	Payments *payments.Client
}

// boardConfigs gives every board the queries and countries searched, and the keyed aggregators their key (env) and,
// when token is set (credit tracker on), the keys an admin set, read on every run.
func boardConfigs(c utils.AppConfig, token func(kind string) string) map[string]feeds.BoardConfig {
	out := map[string]feeds.BoardConfig{}
	for _, kind := range feeds.BoardKinds {
		out[kind] = feeds.BoardConfig{Queries: c.BoardQueries, Countries: c.BoardCountries}
	}
	set := func(kind, key, id string, countries []string) {
		cfg := out[kind]
		cfg.Key, cfg.ID = key, id
		if token != nil {
			cfg.Token = func() string { return token(kind) }
		}
		if len(countries) > 0 {
			cfg.Countries = countries
		}
		out[kind] = cfg
	}
	set(feeds.Adzuna, c.AdzunaAppKey, c.AdzunaAppID, nil)
	set(feeds.JSearch, c.JSearchAPIKey, "", nil)
	set(feeds.TheirStack, c.TheirStackAPIKey, "", c.TheirStackCountries)
	set(feeds.Careerjet, "", c.CareerjetAPIKey, nil)
	return out
}

func InitServices(config utils.AppConfig, repos *repositories.Repositories) *Services {
	aiClient := ai.New(config.AiAPIURL, config.InternalAPIKey)
	// The admin credit tracker: keyed boards report the calls they spent, and the keys an admin set win over env.
	stats := statistics.New(config.StatisticsAPIURL, config.InternalAPIKey)
	var token func(kind string) string
	if stats.Enabled() {
		token = stats.Token
	}
	reader := feeds.NewReader(config.CollectorUserAgent)
	publicReader := feeds.NewPublicReader(config.CollectorUserAgent)
	var cover CoverRenderer
	var pages PageRenderer
	if m := logos.NewMutool(); m != nil {
		cover, pages = m, m
	} else {
		utils.Logger.Logger.Warnw("mutool not found: logos are not read from book covers")
	}
	logoFinder := NewLogoFinderService(repos.LogoAuto, repos.Book, logos.New(publicReader.Fetch), cover, aiClient, config.FrontendURL)
	bookAdmin := NewBookAdminService(repos.Book, repos.Job, aiClient, config.FrontendURL, logoFinder, repos.Auto, aiClient)
	// One publisher for the whole service.
	events := core.NewPublisher(config.RabbitMQURL)
	var paymentsClient *payments.Client
	if config.PaymentsAPIURL != "" {
		paymentsClient = payments.New(config.PaymentsAPIURL, config.InternalAPIKey)
	}
	return &Services{
		Erase:         NewEraseService(repos.Erase),
		Collect:       NewCollectService(repos.Source, repos.Job, reader, feeds.NewBoardSet(boardConfigs(config, token), reader), repos.Prefs, aiClient, logoFinder, stats.Report),
		Review:        NewReviewService(repos.Job, aiClient, logoFinder),
		BookAdmin:     bookAdmin,
		AutoPublish:   NewAutoPublishService(repos.Auto, bookAdmin),
		Job:           NewJobService(repos.Job, repos.Prefs, repos.Book, repos.Source, logoFinder),
		Book:          NewBookService(repos.Book, repos.Job, repos.Prefs),
		Preferences:   NewPreferencesService(repos.Prefs, repos.Job, events),
		Alert:         NewAlertService(repos.Alert, repos.Job, events),
		Logo:          NewLogoService(repos.Logo),
		LogoFinder:    logoFinder,
		OfferRead:     NewOfferReadService(publicReader, aiClient),
		CompanySearch: NewCompanySearchService(repos.Job),
		BookPreview:   NewBookPreviewService(repos.Job, repos.Book, pages),
		Clients: &Clients{
			Ai:       aiClient,
			Account:  account.New(config.AccountAPIURL, config.InternalAPIKey),
			Payments: paymentsClient,
		},
	}
}
