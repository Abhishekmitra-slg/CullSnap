package storage

import (
	"cullsnap/internal/connection"
	"cullsnap/internal/permission"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// createConnections adds the programs the person let in, and what they allow each
// caller.
func createConnections(tx *sql.Tx) error {
	queries := []string{
		`CREATE TABLE IF NOT EXISTS connections (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			program TEXT NOT NULL,
			secret_sha256 TEXT NOT NULL,
			enabled INTEGER NOT NULL DEFAULT 1,
			folders TEXT NOT NULL DEFAULT 'shown',
			people_names INTEGER NOT NULL DEFAULT 0,
			consent_version INTEGER NOT NULL,
			added_by_us INTEGER NOT NULL DEFAULT 0,
			entry_name TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			last_used INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS tool_permissions (
			origin TEXT NOT NULL,
			caller_id TEXT NOT NULL,
			tool_group TEXT NOT NULL,
			value TEXT NOT NULL,
			folder TEXT NOT NULL DEFAULT '',
			dest TEXT NOT NULL DEFAULT '',
			max_files INTEGER NOT NULL DEFAULT 0,
			max_per_day INTEGER NOT NULL DEFAULT 0,
			until INTEGER NOT NULL DEFAULT 0,
			last_used INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (origin, caller_id, tool_group)
		)`,
	}
	for _, query := range queries {
		if _, err := tx.Exec(query); err != nil {
			return fmt.Errorf("failed to create the tables of connections: %w", err)
		}
	}
	return nil
}

// AddConnection stores a new connection.
func (s *SQLiteStore) AddConnection(c *connection.Connection) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`INSERT INTO connections
		(id, name, program, secret_sha256, enabled, folders, people_names, consent_version, added_by_us, entry_name, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Name, c.Program, c.SecretSHA256, c.Enabled, c.Folders, c.PeopleNames, c.ConsentVersion,
		c.AddedByUs, c.EntryName, c.CreatedAt.Unix())
	if err != nil {
		return fmt.Errorf("failed to add a connection: %w", err)
	}
	return nil
}

// Connections returns every connection, the oldest first.
func (s *SQLiteStore) Connections() ([]connection.Connection, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(`SELECT id, name, program, secret_sha256, enabled, folders, people_names,
		consent_version, added_by_us, entry_name, created_at, last_used FROM connections ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("failed to read the connections: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var found []connection.Connection
	for rows.Next() {
		var c connection.Connection
		var created, used int64
		if err := rows.Scan(&c.ID, &c.Name, &c.Program, &c.SecretSHA256, &c.Enabled, &c.Folders, &c.PeopleNames,
			&c.ConsentVersion, &c.AddedByUs, &c.EntryName, &created, &used); err != nil {
			return nil, fmt.Errorf("failed to read a connection: %w", err)
		}
		c.CreatedAt = time.Unix(created, 0).UTC()
		if used > 0 {
			c.LastUsed = time.Unix(used, 0).UTC()
		}
		found = append(found, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the connections: %w", err)
	}
	return found, nil
}

// ErrNoConnection is returned for a connection that does not exist.
var ErrNoConnection = errors.New("there is no such connection")

// SetConnectionEnabled pauses or resumes a connection.
func (s *SQLiteStore) SetConnectionEnabled(id string, enabled bool) error {
	return s.changeConnection(`UPDATE connections SET enabled = ? WHERE id = ?`, enabled, id)
}

// SetConnectionFolders stores which folders a connection may work on.
func (s *SQLiteStore) SetConnectionFolders(id, folders string) error {
	return s.changeConnection(`UPDATE connections SET folders = ? WHERE id = ?`, folders, id)
}

// TouchConnection notes when a connection was last used.
func (s *SQLiteStore) TouchConnection(id string, at time.Time) error {
	return s.changeConnection(`UPDATE connections SET last_used = ? WHERE id = ?`, at.Unix(), id)
}

func (s *SQLiteStore) changeConnection(query string, value any, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	result, err := s.db.Exec(query, value, id)
	if err != nil {
		return fmt.Errorf("failed to change a connection: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to change a connection: %w", err)
	}
	if changed == 0 {
		return ErrNoConnection
	}
	return nil
}

// RemoveConnection removes a connection together with what it was allowed. The
// record of what it did stays.
func (s *SQLiteStore) RemoveConnection(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("failed to remove a connection: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM tool_permissions WHERE origin = ? AND caller_id = ?`, permission.Connection, id); err != nil {
		return fmt.Errorf("failed to remove a connection's permissions: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM connections WHERE id = ?`, id); err != nil {
		return fmt.Errorf("failed to remove a connection: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to remove a connection: %w", err)
	}
	return nil
}

// SetPermissionRule stores what the person has set for one caller and group,
// in place of what was set before. Whether the value is one the group allows is
// for the caller of this method; the gate holds every value to the table anyway.
func (s *SQLiteStore) SetPermissionRule(r *permission.Rule) error {
	var until int64
	if !r.Until.IsZero() {
		until = r.Until.Unix()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`INSERT OR REPLACE INTO tool_permissions
		(origin, caller_id, tool_group, value, folder, dest, max_files, max_per_day, until)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.Origin, r.CallerID, r.Group, r.Value, r.Folder, r.Dest, r.MaxFiles, r.MaxPerDay, until)
	if err != nil {
		return fmt.Errorf("failed to store a permission: %w", err)
	}
	return nil
}

// PermissionRules returns what the person has set for a caller.
func (s *SQLiteStore) PermissionRules(origin permission.Origin, callerID string) ([]permission.Rule, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(`SELECT tool_group, value, folder, dest, max_files, max_per_day, until
		FROM tool_permissions WHERE origin = ? AND caller_id = ? ORDER BY tool_group`, origin, callerID)
	if err != nil {
		return nil, fmt.Errorf("failed to read the permissions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var rules []permission.Rule
	for rows.Next() {
		r := permission.Rule{Origin: origin, CallerID: callerID}
		var until int64
		if err := rows.Scan(&r.Group, &r.Value, &r.Folder, &r.Dest, &r.MaxFiles, &r.MaxPerDay, &until); err != nil {
			return nil, fmt.Errorf("failed to read a permission: %w", err)
		}
		if until > 0 {
			r.Until = time.Unix(until, 0).UTC()
		}
		rules = append(rules, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the permissions: %w", err)
	}
	return rules, nil
}
