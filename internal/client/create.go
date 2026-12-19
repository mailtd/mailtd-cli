package client

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/bits"
	"strconv"
	"strings"
	"time"
)

// The saved-mailbox endpoint accepts an auth key and, for guests, an inline
// proof. Managed mailboxes use the authenticated v2 CreateAccount instead.
type MailboxCredentials struct {
	ID      string `json:"id"`
	Address string `json:"address"`
	Token   string `json:"token"`
}

type inlineProof struct {
	Time       int64  `json:"t"`
	Nonce      string `json:"n"`
	Difficulty int    `json:"d"`
	Token      string `json:"token,omitempty"`
}

const (
	initialDifficulty = 15
	maxDifficulty     = 23
	maxStepUps        = 3
)

func (p *inlineProof) solve(ctx context.Context, address string) error {
	p.Time = time.Now().Unix()
	buf := make([]byte, 0, len(address)+40)
	buf = append(buf, strings.ToLower(strings.TrimSpace(address))...)
	prefix := strconv.AppendInt(buf, p.Time, 10)
	for n := uint64(0); ; n++ {
		if n%1024 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		candidate := strconv.AppendUint(prefix, n, 10)
		hash := sha256.Sum256(candidate)
		if bits.LeadingZeros32(binary.BigEndian.Uint32(hash[:4])) >= p.Difficulty {
			p.Nonce = string(candidate[len(prefix):])
			return nil
		}
	}
}

func (c *Client) CreateSavedAccount(ctx context.Context, address, authKey string) (MailboxCredentials, error) {
	body := struct {
		Address string       `json:"address"`
		AuthKey string       `json:"auth_key"`
		Proof   *inlineProof `json:"pow,omitempty"`
	}{Address: address, AuthKey: authKey}
	if c.token == "" {
		body.Proof = &inlineProof{Difficulty: initialDifficulty}
	}
	for steps := 0; ; steps++ {
		if body.Proof != nil {
			if err := body.Proof.solve(ctx, address); err != nil {
				return MailboxCredentials{}, err
			}
		}
		data, err := c.Request(ctx, "POST", "/accounts", body)
		if err != nil {
			var api *APIError
			if c.token != "" && errors.As(err, &api) && api.Code == "proof of work required" {
				api.Message = "Personal API token was not recognized. Check MAILTD_TOKEN or your saved login."
			}
			return MailboxCredentials{}, err
		}
		var response struct {
			MailboxCredentials
			Status   string `json:"status"`
			Required int    `json:"required_difficulty"`
		}
		if err := json.Unmarshal(data, &response); err != nil {
			return MailboxCredentials{}, fmt.Errorf("parsing mailbox: %w", err)
		}
		if response.Status != "retry" {
			if response.ID == "" || response.Address == "" || response.Token == "" {
				return MailboxCredentials{}, errors.New("incomplete mailbox creation response")
			}
			return response.MailboxCredentials, nil
		}
		// Only an explicit step-up confirms that the previous POST did not create a mailbox.
		// Its token is a one-use challenge, never a mailbox credential.
		if body.Proof == nil || response.ID != "" || response.Address != "" || response.Token == "" ||
			response.Required <= body.Proof.Difficulty || response.Required > maxDifficulty {
			return MailboxCredentials{}, errors.New("invalid mailbox proof challenge")
		}
		if steps >= maxStepUps {
			return MailboxCredentials{}, errors.New("mailbox proof challenge limit reached")
		}
		body.Proof = &inlineProof{Difficulty: response.Required, Token: response.Token}
		// The server counts the challenge request against the one-second creation window.
		if err := sleepContext(ctx, time.Second); err != nil {
			return MailboxCredentials{}, err
		}
	}
}
