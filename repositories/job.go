package repositories

// JobRepository is the only layer that touches PostgreSQL for job data.
// Use store.Conn(ctx), a context from QueryTimeout, and return MapError(err).
type JobRepository interface {
}

type jobRepository struct {
	store *Store
}

func NewJobRepository(store *Store) JobRepository {
	return &jobRepository{store: store}
}
