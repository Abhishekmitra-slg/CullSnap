package storage

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Where an assistant's program comes from.
const (
	AgentInstalled = "installed" // by CullSnap
	AgentFound     = "found"     // already on the computer
	AgentCustom    = "custom"    // added by the person with its command
)

// Agent is an assistant the person has added.
type Agent struct {
	ID     string // catalog id, or "custom-" and a number of its own
	Source string // AgentInstalled, AgentFound or AgentCustom
	Path   string // of one found or added by its command
	Args   []string
	// ProgramSize and ProgramModified are those of Path when it was added, so
	// that an update can be told.
	ProgramSize     int64
	ProgramModified int64
	// Model is the person's choice, "" for the assistant's own.
	Model            string
	AgreementVersion string
	AgreementAt      int64
	// ConsentVersion is the version of the setup sheet that was agreed to, 0 for
	// none.
	ConsentVersion int
}

// AgentAction is one tool call of a run.
type AgentAction struct {
	At       int64  `json:"at"` // Unix seconds
	Action   string `json:"action"`
	Decision string `json:"decision"`
	Photos   int    `json:"photos"`
	Result   string `json:"result"`
}

const agentColumns = `id, source, path, args, model, agreement_version, agreement_at, consent_version,
	program_size, program_modified`

func scanAgent(row interface{ Scan(...any) error }) (agent Agent, err error) {
	var args string
	if err := row.Scan(&agent.ID, &agent.Source, &agent.Path, &args, &agent.Model, &agent.AgreementVersion,
		&agent.AgreementAt, &agent.ConsentVersion, &agent.ProgramSize, &agent.ProgramModified); err != nil {
		return Agent{}, err
	}
	if err := json.Unmarshal([]byte(args), &agent.Args); err != nil {
		return Agent{}, fmt.Errorf("failed to read an assistant's command: %w", err)
	}
	return agent, nil
}

// Agents returns the added assistants, the first added first.
func (s *SQLiteStore) Agents() (agents []Agent, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(`SELECT ` + agentColumns + ` FROM agents ORDER BY added_at, id`)
	if err != nil {
		return nil, fmt.Errorf("failed to read the assistants: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		agent, err := scanAgent(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to read an assistant: %w", err)
		}
		agents = append(agents, agent)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the assistants: %w", err)
	}
	return agents, nil
}

// Agent returns an added assistant, and whether there is one of this id.
func (s *SQLiteStore) Agent(id string) (agent Agent, found bool, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	agent, err = scanAgent(s.db.QueryRow(`SELECT `+agentColumns+` FROM agents WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Agent{}, false, nil
	}
	if err != nil {
		return Agent{}, false, fmt.Errorf("failed to read an assistant: %w", err)
	}
	return agent, true, nil
}

// SaveAgent adds an assistant or replaces what is stored of it.
func (s *SQLiteStore) SaveAgent(agent Agent) error {
	args, err := json.Marshal(append([]string{}, agent.Args...))
	if err != nil {
		return fmt.Errorf("failed to write an assistant's command: %w", err)
	}
	err = s.inTransaction(func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO agents (id, source, path, args, model, agreement_version, agreement_at,
			consent_version, added_at, program_size, program_modified) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET source = excluded.source, path = excluded.path, args = excluded.args,
			model = excluded.model, agreement_version = excluded.agreement_version,
			agreement_at = excluded.agreement_at, consent_version = excluded.consent_version,
			program_size = excluded.program_size, program_modified = excluded.program_modified`,
			agent.ID, agent.Source, agent.Path, string(args), agent.Model, agent.AgreementVersion,
			agent.AgreementAt, agent.ConsentVersion, time.Now().Unix(), agent.ProgramSize, agent.ProgramModified)
		return err
	})
	if err != nil {
		return fmt.Errorf("failed to save an assistant: %w", err)
	}
	return nil
}

// SetAgentModel keeps the person's choice of model. Only the model is written:
// the choice is made while the program answers, and what else is stored of the
// assistant may have changed meanwhile.
func (s *SQLiteStore) SetAgentModel(id, model string) error {
	err := s.inTransaction(func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE agents SET model = ? WHERE id = ?`, model, id)
		return err
	})
	if err != nil {
		return fmt.Errorf("failed to keep the choice of model: %w", err)
	}
	return nil
}

// SetAgentInstalled records that CullSnap installed the assistant after the
// person accepted its maker's agreement. The model stays. The yes to sending
// photos stays only for one that was installed before: a yes given for another
// program of the same name does not carry over.
func (s *SQLiteStore) SetAgentInstalled(id, agreementVersion string) error {
	now := time.Now().Unix()
	err := s.inTransaction(func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO agents (id, source, path, args, model, agreement_version, agreement_at,
			consent_version, added_at) VALUES (?, ?, '', '[]', '', ?, ?, 0, ?)
			ON CONFLICT (id) DO UPDATE SET source = excluded.source, path = '', args = '[]',
			agreement_version = excluded.agreement_version, agreement_at = excluded.agreement_at,
			consent_version = CASE source WHEN excluded.source THEN consent_version ELSE 0 END`,
			id, AgentInstalled, agreementVersion, now, now)
		return err
	})
	if err != nil {
		return fmt.Errorf("failed to record an assistant's install: %w", err)
	}
	return nil
}

// SetAgentConsent keeps the version of the setup sheet that the person agreed to.
// It changes only an assistant that is still there, so that a late yes can't add
// a removed one again.
func (s *SQLiteStore) SetAgentConsent(id string, version int) error {
	err := s.inTransaction(func(tx *sql.Tx) error {
		result, err := tx.Exec(`UPDATE agents SET consent_version = ? WHERE id = ?`, version, id)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err == nil && changed == 0 {
			err = sql.ErrNoRows
		}
		return err
	})
	if err != nil {
		return fmt.Errorf("failed to keep the yes for an assistant: %w", err)
	}
	return nil
}

// DeleteAgent forgets an added assistant and with it every yes given for it.
func (s *SQLiteStore) DeleteAgent(id string) error {
	err := s.inTransaction(func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM agents WHERE id = ?`, id)
		return err
	})
	if err != nil {
		return fmt.Errorf("failed to remove an assistant: %w", err)
	}
	return nil
}

// RunName returns the name of the assistant or program of a run, "" for a run
// there is none of.
func (s *SQLiteStore) RunName(run int64) (name string, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	err = s.db.QueryRow(`SELECT s.name FROM ai_runs r JOIN ai_sources s ON s.id = r.source_id WHERE r.id = ?`, run).Scan(&name)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("failed to read who did a run: %w", err)
	}
	return name, nil
}

// RunFolder returns the folder of a run, "" for a run there is none of.
func (s *SQLiteStore) RunFolder(run int64) (dir string, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	err = s.db.QueryRow(`SELECT dir FROM ai_runs WHERE id = ?`, run).Scan(&dir)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to read the folder of a run: %w", err)
	}
	return dir, nil
}

// AgentActions returns the tool calls of a run, the oldest first.
func (s *SQLiteStore) AgentActions(run int64) (actions []AgentAction, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(`SELECT at, action, decision, photos, result FROM agent_actions WHERE run_id = ? ORDER BY id`, run)
	if err != nil {
		return nil, fmt.Errorf("failed to read the tool calls: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()

	actions = []AgentAction{}
	for rows.Next() {
		var a AgentAction
		if err := rows.Scan(&a.At, &a.Action, &a.Decision, &a.Photos, &a.Result); err != nil {
			return nil, fmt.Errorf("failed to read a tool call: %w", err)
		}
		actions = append(actions, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the tool calls: %w", err)
	}
	return actions, nil
}
