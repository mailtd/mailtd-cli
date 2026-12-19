package cmd

import (
	"sync"

	"github.com/mailtd/mailtd-cli/internal/config"
)

// cfgMu protects the global cfg during concurrent MCP tool calls.
var cfgMu sync.RWMutex

// Serialize writers, but let readers use the last saved snapshot during disk I/O.
// Mutations replace mailbox entries since Snapshot shares the mailbox pointers.
var cfgSaveMu sync.Mutex

func cfgAtomicSave(mutate func(*config.Config) error) error {
	cfgSaveMu.Lock()
	defer cfgSaveMu.Unlock()
	cfgMu.RLock()
	next := cfg.Snapshot()
	cfgMu.RUnlock()
	if err := mutate(&next); err != nil {
		return err
	}
	if err := next.Save(); err != nil {
		return err
	}
	cfgMu.Lock()
	cfg.Restore(next)
	cfgMu.Unlock()
	return nil
}
