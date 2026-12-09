// Package store provides MySQL-backed storage for the nanoui backend.
package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

// Plan is a subscription_plans row.
type Plan struct {
	ID         int64    `json:"id"`
	Code       string   `json:"code"`
	Name       string   `json:"name"`
	Tier       string   `json:"tier"`
	PriceCents int64    `json:"price_cents"`
	Currency   string   `json:"currency"`
	Interval   string   `json:"interval"`
	Features   []string `json:"features"`
}

// Order is a subscription_orders row.
type Order struct {
	ID          int64      `json:"id"`
	OrderNo     string     `json:"order_no"`
	UserID      string     `json:"user_id"`
	PlanCode    string     `json:"plan_code"`
	AmountCents int64      `json:"amount_cents"`
	Currency    string     `json:"currency"`
	Status      string     `json:"status"`
	ProviderTxn string     `json:"provider_txn_id,omitempty"`
	PaidAt      *time.Time `json:"paid_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

// Account is a users row surfaced to the miniapp.
type Account struct {
	UserID      string   `json:"account_id"`
	DisplayName string   `json:"display_name"`
	Tier        string   `json:"tier"`
	Status      string   `json:"status"`
	Bindings    []string `json:"bindings"`
}

// Preferences is a binding_agent_preferences row.
type Preferences struct {
	BindingID int64          `json:"-"`
	AgentID   string         `json:"-"`
	Values    map[string]any `json:"-"`
}

// Store wraps the MySQL database.
type Store struct {
	db *sql.DB
}

// New opens a MySQL connection.
func New(dsn string) (*Store, error) {
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)
	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("ping mysql: %w", err)
	}
	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// GetAccount returns the miniapp account view for a user.
func (s *Store) GetAccount(userID string) (*Account, error) {
	acct := &Account{UserID: userID}
	err := s.db.QueryRow(
		`SELECT COALESCE(display_name,''), COALESCE(tier,'free'), COALESCE(status,'active')
		 FROM users WHERE id = ?`, userID,
	).Scan(&acct.DisplayName, &acct.Tier, &acct.Status)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get account: %w", err)
	}

	rows, err := s.db.Query(
		`SELECT channel FROM user_channels WHERE user_id = ? AND enabled = TRUE ORDER BY binding_id ASC`, userID)
	if err != nil {
		return nil, fmt.Errorf("get bindings: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var channel string
		if err := rows.Scan(&channel); err == nil {
			acct.Bindings = append(acct.Bindings, channel)
		}
	}
	return acct, nil
}

// GetCurrentBinding returns the binding ID for a user's first enabled channel.
func (s *Store) GetCurrentBinding(userID string) (int64, error) {
	var bindingID int64
	err := s.db.QueryRow(
		`SELECT binding_id FROM user_channels WHERE user_id = ? AND enabled = TRUE ORDER BY binding_id ASC LIMIT 1`,
		userID,
	).Scan(&bindingID)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("get current binding: %w", err)
	}
	return bindingID, nil
}

// ListPlans returns enabled subscription plans.
func (s *Store) ListPlans() ([]Plan, error) {
	rows, err := s.db.Query(
		"SELECT id, code, name, tier, price_cents, currency, `interval`, COALESCE(features, '[]') FROM subscription_plans WHERE enabled = TRUE ORDER BY price_cents ASC")
	if err != nil {
		return nil, fmt.Errorf("list plans: %w", err)
	}
	defer rows.Close()

	var plans []Plan
	for rows.Next() {
		var p Plan
		var features []byte
		if err := rows.Scan(&p.ID, &p.Code, &p.Name, &p.Tier, &p.PriceCents, &p.Currency, &p.Interval, &features); err != nil {
			return nil, fmt.Errorf("scan plan: %w", err)
		}
		_ = json.Unmarshal(features, &p.Features)
		plans = append(plans, p)
	}
	return plans, rows.Err()
}

// GetLatestOrder returns a user's most recent subscription order.
func (s *Store) GetLatestOrder(userID string) (*Order, error) {
	var o Order
	var paidAt sql.NullTime
	err := s.db.QueryRow(
		`SELECT id, order_no, user_id, plan_code, amount_cents, currency, status, COALESCE(provider_txn_id,''), paid_at, created_at
		 FROM subscription_orders WHERE user_id = ? ORDER BY created_at DESC LIMIT 1`, userID,
	).Scan(&o.ID, &o.OrderNo, &o.UserID, &o.PlanCode, &o.AmountCents, &o.Currency, &o.Status, &o.ProviderTxn, &paidAt, &o.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get latest order: %w", err)
	}
	if paidAt.Valid {
		o.PaidAt = &paidAt.Time
	}
	return &o, nil
}

// CreateOrder inserts a pending subscription order and returns it.
func (s *Store) CreateOrder(userID, planCode string) (*Order, error) {
	var plan Plan
	err := s.db.QueryRow(
		"SELECT id, code, name, tier, price_cents, currency, `interval`, COALESCE(features,'[]') FROM subscription_plans WHERE code = ? AND enabled = TRUE", planCode,
	).Scan(&plan.ID, &plan.Code, &plan.Name, &plan.Tier, &plan.PriceCents, &plan.Currency, &plan.Interval, &plan.Features)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("plan %q not found", planCode)
	}
	if err != nil {
		return nil, fmt.Errorf("get plan: %w", err)
	}

	orderNo := newOrderNo()
	result, err := s.db.Exec(
		`INSERT INTO subscription_orders (order_no, user_id, plan_code, amount_cents, currency, status)
		 VALUES (?, ?, ?, ?, ?, 'pending')`,
		orderNo, userID, planCode, plan.PriceCents, plan.Currency,
	)
	if err != nil {
		return nil, fmt.Errorf("insert order: %w", err)
	}
	id, _ := result.LastInsertId()

	return &Order{
		ID:          id,
		OrderNo:     orderNo,
		UserID:      userID,
		PlanCode:    planCode,
		AmountCents: plan.PriceCents,
		Currency:    plan.Currency,
		Status:      "pending",
		CreatedAt:   time.Now(),
	}, nil
}

// GetPreferences loads preferences for a binding+agent, or an empty map.
func (s *Store) GetPreferences(bindingID int64, agentID string) (map[string]any, error) {
	var raw []byte
	err := s.db.QueryRow(
		`SELECT COALESCE(preferences, '{}') FROM binding_agent_preferences WHERE binding_id = ? AND agent_id = ?`,
		bindingID, agentID,
	).Scan(&raw)
	if err == sql.ErrNoRows {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get preferences: %w", err)
	}
	var values map[string]any
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil, fmt.Errorf("decode preferences: %w", err)
	}
	return values, nil
}

// SetPreferences upserts preferences for a binding+agent.
func (s *Store) SetPreferences(bindingID int64, agentID string, values map[string]any) error {
	raw, err := json.Marshal(values)
	if err != nil {
		return fmt.Errorf("encode preferences: %w", err)
	}
	_, err = s.db.Exec(
		`INSERT INTO binding_agent_preferences (binding_id, agent_id, preferences)
		 VALUES (?, ?, ?)
		 ON DUPLICATE KEY UPDATE preferences = VALUES(preferences)`,
		bindingID, agentID, raw,
	)
	if err != nil {
		return fmt.Errorf("set preferences: %w", err)
	}
	return nil
}

// FirstAgentID returns the user's first agent ID, or "assistant" as a fallback.
func (s *Store) FirstAgentID(userID string) (string, error) {
	var agentID string
	err := s.db.QueryRow(
		`SELECT id FROM agents WHERE user_id = ? AND status = 'active' ORDER BY created_at ASC LIMIT 1`, userID,
	).Scan(&agentID)
	if err == sql.ErrNoRows {
		return "assistant", nil
	}
	if err != nil {
		return "", fmt.Errorf("get first agent: %w", err)
	}
	return agentID, nil
}

func newOrderNo() string {
	now := time.Now()
	randSuffix := time.Now().UnixNano() % 100000
	return fmt.Sprintf("WX%d%05d", now.Unix(), randSuffix)
}
