// Package session keeps the logins of the browsers. The browser has only a random ID, never a token.
package session

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Scrollout/scrollout-f2/admin-ui/internal/platform"
	"github.com/Scrollout/scrollout-f2/admin-ui/internal/store"
)

var (
	// ErrEnded says that the person must log in again.
	ErrEnded = errors.New("the session has ended")
	// ErrProviderIsAway says that the session stays, but works only after the identity provider answers again.
	ErrProviderIsAway = errors.New("the identity provider does not answer")
	// ErrRefused is the answer of a Refresher if the provider ended the login, e.g. because the account is gone.
	ErrRefused = errors.New("refused by the identity provider")
)

const (
	keySize = 32
	idSize  = 32
	// A token must not end on its way to the settings API.
	renewBefore = 10 * time.Second
	// The provider counts its own hour without activity from the last refresh, and does not see each use of a session.
	// So its session can end earlier by this time.
	providerDelay = time.Minute
	// More than one call of the identity provider, and less than the time limit of the database.
	openTime = 9 * time.Second
)

// Reasons in the log.
const (
	reasonTimeLimit  = "time limit"
	reasonUnreadable = "tokens not readable"
)

// Tokens belong to one login.
type Tokens struct {
	Access  string    `json:"access"`
	Refresh string    `json:"refresh"`
	ID      string    `json:"id"`
	Expires time.Time `json:"expires"`
	// Received is the time when the provider gave these tokens.
	Received time.Time `json:"received"`
}

// Session is an open login with a valid access token.
type Session struct {
	Account store.Account
	Tokens  Tokens
}

// TimeLeft says when a session ends if nobody uses it.
type TimeLeft struct {
	Time time.Duration
	// CanExtend is false if the limit of 24 hours comes first.
	CanExtend bool
}

// Purpose says if a request extends the session.
type Purpose int

const (
	// Use is an action of the person. It starts the hour without activity again.
	Use Purpose = iota
	// Watch is a question of the script in the page. Nobody has to be there.
	Watch
)

// Refresher gets new tokens from the identity provider. It returns ErrRefused if the provider ended the login.
// Each other error means that the provider does not answer.
type Refresher interface {
	Refresh(ctx context.Context, account store.Account, old Tokens) (Tokens, error)
}

// Sessions starts, opens and ends sessions.
type Sessions struct {
	logger   *slog.Logger
	store    *store.Store
	provider Refresher
	cipher   cipher.AEAD
}

// New needs a key of 256 bits for the tokens in the database.
func New(logger *slog.Logger, sessions *store.Store, provider Refresher, key []byte) (*Sessions, error) {
	if len(key) != keySize {
		return nil, fmt.Errorf("the key for the sessions has %d bytes, and needs %d", len(key), keySize)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("prepare the encryption: %w", err)
	}
	// This mode puts a new random nonce before each text.
	gcm, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, fmt.Errorf("prepare the encryption: %w", err)
	}
	return &Sessions{logger: logger, store: sessions, provider: provider, cipher: gcm}, nil
}

// HashOf is the key of a session in the database.
func HashOf(id string) store.Hash { return sha256.Sum256([]byte(id)) }

// Start stores a new session and gives its ID for the cookie. It also ends all expired sessions.
func (s *Sessions) Start(ctx context.Context, account store.Account, tokens Tokens) (string, error) {
	random := make([]byte, idSize)
	// Read never returns an error. The program ends if the system has no random numbers.
	_, _ = rand.Read(random)
	id := base64.RawURLEncoding.EncodeToString(random)
	hash := HashOf(id)
	sealed, err := s.seal(hash, tokens)
	if err != nil {
		return "", err
	}
	expired, err := s.store.AddSession(ctx, store.Session{ID: hash, Account: account, Tokens: sealed})
	if err != nil {
		return "", fmt.Errorf("store the session: %w", err)
	}
	for _, old := range expired {
		s.logEnd(ctx, old, reasonTimeLimit)
	}
	return id, nil
}

// Open gives the session with a valid access token, or ErrEnded, or ErrProviderIsAway. With an error, it gives only the account, if known.
func (s *Sessions) Open(ctx context.Context, id string, purpose Purpose) (Session, error) {
	// A person can close the page while the provider gives new tokens. The old refresh token does not work after that,
	// so the new one must still be stored.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), openTime)
	defer cancel()
	var opened Session
	ended := ""
	err := s.store.UseSession(ctx, HashOf(id), func(found store.Session) (store.Change, error) {
		opened.Account = found.Account
		change := store.Change{Used: purpose == Use}
		if found.Expired {
			ended = reasonTimeLimit
			return store.Change{Remove: true}, nil
		}
		tokens, err := s.unseal(found.ID, found.Tokens)
		if err != nil {
			ended = reasonUnreadable
			return store.Change{Remove: true}, nil //nolint:nilerr // The reason is in the log.
		}
		opened.Tokens, change.Tokens, err = s.renew(platform.WithAccount(ctx, found.Account.Subject), found, tokens, purpose)
		if errors.Is(err, ErrRefused) {
			ended = ErrRefused.Error()
			return store.Change{Remove: true}, nil
		}
		return change, err
	})
	switch {
	case errors.Is(err, store.ErrNotFound):
		return Session{}, ErrEnded
	case err != nil:
		return Session{Account: opened.Account}, fmt.Errorf("open the session: %w", err)
	case ended != "":
		s.logEnd(ctx, opened.Account, ended)
		return Session{Account: opened.Account}, ErrEnded
	}
	return opened, nil
}

// AccountOf names the person of an open session, or gives ErrEnded. It needs no provider and does not extend the session.
func (s *Sessions) AccountOf(ctx context.Context, id string) (store.Account, error) {
	var account store.Account
	err := s.store.UseSession(ctx, HashOf(id), func(found store.Session) (store.Change, error) {
		if found.Expired {
			return store.Change{}, ErrEnded
		}
		account = found.Account
		return store.Change{}, nil
	})
	if errors.Is(err, store.ErrNotFound) {
		return store.Account{}, ErrEnded
	}
	return account, err
}

// Left gives the time until the end of an open session, or ErrEnded. The question does not extend the session.
func (s *Sessions) Left(ctx context.Context, id string) (TimeLeft, error) {
	var left TimeLeft
	err := s.store.UseSession(ctx, HashOf(id), func(found store.Session) (store.Change, error) {
		if found.Expired {
			return store.Change{}, ErrEnded
		}
		end := min(found.LeftInTotal, found.LeftWithoutActivity) - providerDelay
		left = TimeLeft{Time: max(0, end), CanExtend: found.LeftInTotal > found.LeftWithoutActivity}
		return store.Change{}, nil
	})
	if errors.Is(err, store.ErrNotFound) {
		return TimeLeft{}, ErrEnded
	}
	return left, err
}

// renew gives the tokens to use, and their encrypted form if they are new.
// A use also gets new tokens for the session of the provider: otherwise, that one could end while the person works.
func (s *Sessions) renew(ctx context.Context, found store.Session, old Tokens, purpose Purpose) (Tokens, []byte, error) {
	left := time.Until(old.Expires)
	if left > renewBefore && (purpose == Watch || time.Since(old.Received) < providerDelay) {
		return old, nil, nil
	}
	renewed, err := s.provider.Refresh(ctx, found.Account, old)
	switch {
	case errors.Is(err, ErrRefused):
		return Tokens{}, nil, err
	case err != nil && left > 0:
		s.logger.WarnContext(ctx, "the old token is still valid, but the provider gave no new one", slog.Any("error", err))
		return old, nil, nil
	case err != nil:
		return Tokens{}, nil, fmt.Errorf("%w: %w", ErrProviderIsAway, err)
	}
	sealed, err := s.seal(found.ID, renewed)
	return renewed, sealed, err
}

// End deletes the session and gives it back for the logout at the provider.
func (s *Sessions) End(ctx context.Context, id string) (Session, error) {
	found, err := s.store.RemoveSession(ctx, HashOf(id))
	if errors.Is(err, store.ErrNotFound) {
		return Session{}, ErrEnded
	}
	if err != nil {
		return Session{}, fmt.Errorf("end the session: %w", err)
	}
	tokens, err := s.unseal(found.ID, found.Tokens)
	if err != nil {
		// The session is gone, which is what counts. Only the logout at the provider misses its hint.
		s.logger.WarnContext(platform.WithAccount(ctx, found.Account.Subject), reasonUnreadable, slog.Any("error", err))
	}
	return Session{Account: found.Account, Tokens: tokens}, nil
}

func (s *Sessions) logEnd(ctx context.Context, account store.Account, reason string) {
	s.logger.InfoContext(ctx, string(platform.EventSessionEnded), slog.String("account", account.Subject), slog.String("reason", reason))
}

// seal binds the encrypted tokens to their row: in another row, unseal fails.
func (s *Sessions) seal(id store.Hash, tokens Tokens) ([]byte, error) {
	plain, err := json.Marshal(tokens)
	if err != nil {
		return nil, fmt.Errorf("encode the tokens: %w", err)
	}
	return s.cipher.Seal(nil, nil, plain, id[:]), nil //nolint:gosec // This cipher makes a random nonce itself.
}

func (s *Sessions) unseal(id store.Hash, sealed []byte) (Tokens, error) {
	plain, err := s.cipher.Open(nil, nil, sealed, id[:])
	if err != nil {
		return Tokens{}, fmt.Errorf("decrypt the tokens: %w", err)
	}
	var tokens Tokens
	if err := json.Unmarshal(plain, &tokens); err != nil {
		return Tokens{}, fmt.Errorf("read the tokens: %w", err)
	}
	return tokens, nil
}
