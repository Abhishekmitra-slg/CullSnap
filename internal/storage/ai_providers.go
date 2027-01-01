package storage

import (
	"cullsnap/internal/budget"
	"cullsnap/internal/logger"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// The monthly limits that a new provider starts with. 0 in a row means no limit,
// so whoever creates a row has to set them.
const (
	DefaultAILimitCost   = 5 * budget.USD
	DefaultAILimitTokens = int64(2_000_000)
)

var (
	// ErrAIProviderNotFound says that no provider has the id.
	ErrAIProviderNotFound = errors.New("AI provider not found")
	// ErrAIProviderChanged says that the row was changed since it was read.
	ErrAIProviderChanged = errors.New("AI provider was changed in the meantime")
)

// AIProvider is a provider that the person set up. Its key is not here.
type AIProvider struct {
	ID        string // "openai-3f9c2a"
	Profile   string
	Name      string
	BaseURL   string
	PlainHTTP bool
	Auth      string
	Model     string
	KeyHint   string // the last 4 characters of the key

	Price       budget.Price
	PriceSource string // "typed", "list", "bundled"
	PriceDate   string

	LimitCost   budget.Money // a month; 0 means none
	LimitTokens int64        // a month; 0 means none

	Probe   string // JSON of llm.Probe
	Consent string // JSON: version, picture version, host, time

	Revision  int64 // raised by every change
	CreatedAt int64 // Unix seconds
}

const aiProviderColumns = `id, profile, name, base_url, plain_http, auth, model, key_hint,
	price_in, price_out, price_source, price_date, limit_cost, limit_tokens, probe, consent,
	revision, created_at`

// SaveAIProvider adds p if its Revision is 0, and otherwise changes the row that
// was read with that revision. It returns the row as stored. A save based on an
// older row is refused with ErrAIProviderChanged, so that it can't bring back,
// for example, a consent that another window has withdrawn.
func (s *SQLiteStore) SaveAIProvider(p AIProvider) (AIProvider, error) {
	if p.ID == "" {
		return AIProvider{}, errors.New("failed to save AI provider: it has no id")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	priceIn, priceOut := int64(-1), int64(-1)
	p.Price.MaxInput = 0 // not stored: it comes with the price list
	if p.Price.Known {
		priceIn, priceOut = int64(p.Price.Input), int64(p.Price.Output)
	} else {
		p.Price = budget.Price{}
	}
	values := []any{
		p.ID, p.Profile, p.Name, p.BaseURL, p.PlainHTTP, p.Auth, p.Model, p.KeyHint,
		priceIn, priceOut, p.PriceSource, p.PriceDate, int64(p.LimitCost), p.LimitTokens, p.Probe, p.Consent,
	}

	var query string
	if p.Revision == 0 {
		if p.CreatedAt == 0 {
			p.CreatedAt = time.Now().Unix()
		}
		query = `INSERT INTO ai_providers (` + aiProviderColumns + `)
			VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?14, ?15, ?16, 1, ?17)
			ON CONFLICT (id) DO NOTHING
			RETURNING revision, created_at`
		values = append(values, p.CreatedAt)
	} else {
		query = `UPDATE ai_providers SET profile = ?2, name = ?3, base_url = ?4, plain_http = ?5, auth = ?6,
			model = ?7, key_hint = ?8, price_in = ?9, price_out = ?10, price_source = ?11, price_date = ?12,
			limit_cost = ?13, limit_tokens = ?14, probe = ?15, consent = ?16, revision = revision + 1
			WHERE id = ?1 AND revision = ?17
			RETURNING revision, created_at`
		values = append(values, p.Revision)
	}

	err := s.db.QueryRow(query, values...).Scan(&p.Revision, &p.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return AIProvider{}, s.whyNotSaved(p.ID)
	}
	if err != nil {
		return AIProvider{}, fmt.Errorf("failed to save AI provider %s: %w", p.ID, err)
	}
	if logger.Log != nil {
		logger.Log.Debug("storage: saved AI provider", "id", p.ID, "revision", p.Revision)
	}
	return p, nil
}

// whyNotSaved tells a removed provider from a changed one. The caller holds s.mu.
func (s *SQLiteStore) whyNotSaved(id string) error {
	var found int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM ai_providers WHERE id = ?", id).Scan(&found); err != nil {
		return fmt.Errorf("failed to look up AI provider %s: %w", id, err)
	}
	if found == 0 {
		return ErrAIProviderNotFound
	}
	return ErrAIProviderChanged
}

// GetAIProvider returns the provider with the id, or ErrAIProviderNotFound.
func (s *SQLiteStore) GetAIProvider(id string) (AIProvider, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	p, err := scanAIProvider(s.db.QueryRow("SELECT "+aiProviderColumns+" FROM ai_providers WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return AIProvider{}, ErrAIProviderNotFound
	}
	if err != nil {
		return AIProvider{}, fmt.Errorf("failed to read AI provider %s: %w", id, err)
	}
	return p, nil
}

// ListAIProviders returns every provider, the oldest first.
func (s *SQLiteStore) ListAIProviders() (providers []AIProvider, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query("SELECT " + aiProviderColumns + " FROM ai_providers ORDER BY created_at, rowid")
	if err != nil {
		return nil, fmt.Errorf("failed to query AI providers: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()

	for rows.Next() {
		p, err := scanAIProvider(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to read an AI provider: %w", err)
		}
		providers = append(providers, p)
	}
	return providers, rows.Err()
}

// DeleteAIProvider removes the provider, if it is there. What it was used for
// stays in ai_usage.
func (s *SQLiteStore) DeleteAIProvider(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := s.db.Exec("DELETE FROM ai_providers WHERE id = ?", id); err != nil {
		return fmt.Errorf("failed to delete AI provider %s: %w", id, err)
	}
	if logger.Log != nil {
		logger.Log.Debug("storage: deleted AI provider", "id", id)
	}
	return nil
}

func scanAIProvider(row interface{ Scan(dest ...any) error }) (AIProvider, error) {
	var p AIProvider
	var priceIn, priceOut int64
	err := row.Scan(&p.ID, &p.Profile, &p.Name, &p.BaseURL, &p.PlainHTTP, &p.Auth, &p.Model, &p.KeyHint,
		&priceIn, &priceOut, &p.PriceSource, &p.PriceDate, &p.LimitCost, &p.LimitTokens, &p.Probe, &p.Consent,
		&p.Revision, &p.CreatedAt)
	if priceIn >= 0 && priceOut >= 0 {
		p.Price = budget.Price{Input: budget.Money(priceIn), Output: budget.Money(priceOut), Known: true}
	}
	return p, err
}
