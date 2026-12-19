package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

const defaultAPI = "https://api.mail.td"

type Mailbox struct {
	Token     string `json:"token"`
	AccountID string `json:"account_id,omitempty"`
}

type Config struct {
	API           string              `json:"api"`
	ActiveMailbox string              `json:"active_mailbox,omitempty"`
	Mailboxes     map[string]*Mailbox `json:"mailboxes,omitempty"`
	ProToken      string              `json:"pro_token,omitempty"`
}

func configPath() string {
	dir, _ := os.UserConfigDir()
	return filepath.Join(dir, "mailtd", "config.json")
}

func Load() *Config {
	c := &Config{API: defaultAPI}
	data, err := os.ReadFile(configPath())
	if err != nil {
		return c
	}
	if err := json.Unmarshal(data, c); err != nil {
		fmt.Fprintf(os.Stderr, "warning: config file corrupted, using defaults: %v\n", err)
		return &Config{API: defaultAPI}
	}
	if c.API == "" {
		c.API = defaultAPI
	}
	if c.Mailboxes == nil {
		c.Mailboxes = make(map[string]*Mailbox)
	}
	return c
}

func (c *Config) Save() error {
	p := configPath()
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	// Preserve the last complete config if a save fails partway through.
	f, err := os.CreateTemp(filepath.Dir(p), ".config-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), p)
}

func (c *Config) ActiveToken() string {
	if c.ActiveMailbox == "" {
		return ""
	}
	if m, ok := c.Mailboxes[c.ActiveMailbox]; ok {
		return m.Token
	}
	return ""
}

func (c *Config) ActiveAccountID() string {
	if c.ActiveMailbox == "" {
		return ""
	}
	if m, ok := c.Mailboxes[c.ActiveMailbox]; ok {
		return m.AccountID
	}
	return ""
}

func (c *Config) SetMailbox(address, token, accountID string) {
	if c.Mailboxes == nil {
		c.Mailboxes = make(map[string]*Mailbox)
	}
	c.Mailboxes[address] = &Mailbox{Token: token, AccountID: accountID}
	c.ActiveMailbox = address
}

func (c *Config) RemoveMailbox(address string) {
	delete(c.Mailboxes, address)
	if c.ActiveMailbox == address {
		c.ActiveMailbox = ""
	}
}

func (c *Config) Snapshot() Config {
	cp := *c
	cp.Mailboxes = make(map[string]*Mailbox, len(c.Mailboxes))
	for k, v := range c.Mailboxes {
		cp.Mailboxes[k] = v
	}
	return cp
}

func (c *Config) Restore(snap Config) {
	*c = snap
}
