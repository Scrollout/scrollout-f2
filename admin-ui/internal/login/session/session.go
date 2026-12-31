// Package session keeps the logins of the browsers. The browser keeps only a random ID, never a token.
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

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/account"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/events"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/database"
	"github.com/Scrollout/scrollout-f2-shared/assert"
	"github.com/Scrollout/scrollout-f2-shared/platform"
	"github.com/Scrollout/scrollout-f2-shared/wait"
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
	// A token must not end on its way to the settings API.
	renewBefore = 10 * time.Second
	// The provider counts its own hour without activity from the last refresh, and does not see each use of a session.
	// So its session can end earlier by this time.
	providerDelay = time.Minute
)

// Reasons in the log.
const (
	reasonTimeLimit  = "time limit"
	reasonUnreadable = "tokens not readable"
)

// Tokens belong to one login.
type Tokens struct {
	Access  string `json:"access"`
	Refresh string `json:"refresh"`
	ID      string `json:"id"`
	// Expires is zero if the provider did not name the end of the access token.
	Expires time.Time `json:"expires"`
	// Received is the time when the provider gave these tokens.
	Received time.Time `json:"received"`
}

// check accepts tokens without a refresh token, an ID token or an end, because a provider can leave them out.
func (t Tokens) check() error {
	return errors.Join(assert.Text("Access", t.Access), assert.Parameter("Received", !t.Received.IsZero(), "set the time of the answer"))
}

// hasUnknownEnd is true if the provider sent no "expires_in" (RFC 6749, section 5.1). Only the settings API then says if the token has ended.
func (t Tokens) hasUnknownEnd() bool { return t.Expires.IsZero() }

// lastsFor says that the access token does not end in this time, as far as this is known.
func (t Tokens) lastsFor(rest time.Duration) bool {
	return t.hasUnknownEnd() || time.Until(t.Expires) > rest
}

// Session is an open login with a valid access token.
type Session struct {
	Account account.Account
	Tokens  Tokens
}

// TimeLeft says when a session ends if nobody uses it.
type TimeLeft struct {
	Time time.Duration
	// CanExtend is false if the limit of 24 hours comes first, or the end of an access token that nothing can renew.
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

// Check refuses each other number.
//
//assertions:check
func (p Purpose) Check() error {
	return assert.Parameter("purpose", p == Use || p == Watch, "use Use or Watch")
}

// Refresher gets new tokens from the identity provider. It returns ErrRefused if the provider ended the login.
// Each other error means that the provider does not answer.
type Refresher interface {
	Refresh(ctx context.Context, person account.Account, old Tokens) (Tokens, error)
}

// Sessions starts, opens and ends sessions. The empty ID is a browser without a cookie, so it is no session.
type Sessions struct {
	logger   *slog.Logger
	store    *database.Store
	provider Refresher
	cipher   cipher.AEAD
}

// New needs a key of 256 bits for the tokens in the database.
func New(logger *slog.Logger, sessions *database.Store, provider Refresher, key []byte) (*Sessions, error) {
	const keySize = 32
	if err := errors.Join(
		assert.Present("logger", logger), assert.Present("sessions", sessions), assert.Present("provider", provider),
		assert.Parameter("key", len(key) == keySize, "use 32 bytes"),
	); err != nil {
		return nil, err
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
func HashOf(id string) database.Hash { return sha256.Sum256([]byte(id)) }

// Start stores a new session and gives its ID for the cookie. It also ends all expired sessions.
func (s *Sessions) Start(ctx context.Context, person account.Account, tokens Tokens) (string, error) {
	const idSize = 32
	random := make([]byte, idSize)
	// Read never returns an error. The program ends if the system has no random numbers.
	_, _ = rand.Read(random)
	id := base64.RawURLEncoding.EncodeToString(random)
	hash := HashOf(id)
	sealed, err := s.seal(hash, tokens)
	if err != nil {
		return "", err
	}
	expired, err := s.store.AddSession(ctx, database.Session{ID: hash, Account: person, Tokens: sealed})
	if err != nil {
		return "", fmt.Errorf("store the session: %w", err)
	}
	for _, old := range expired {
		s.logEnd(ctx, old, reasonTimeLimit)
	}
	return id, nil
}

// Open gives the session with a valid access token, or ErrEnded, or ErrProviderIsAway. With an error, it gives only the account, if known.
// Only one request at a time renews the tokens. Until then, the others use the old access token, or wait if it is not valid any more.
func (s *Sessions) Open(ctx context.Context, id string, purpose Purpose) (Session, error) {
	if err := purpose.Check(); err != nil {
		return Session{}, err
	}
	if id == "" {
		return Session{}, ErrEnded
	}
	// So long a request without a valid token waits for the renewal of another request.
	const waitTime = 9 * time.Second
	limit, cancel := context.WithTimeout(ctx, waitTime)
	defer cancel()
	backoff := wait.Backoff{First: 50 * time.Millisecond, Max: 500 * time.Millisecond}
	for {
		opened, err := s.read(ctx, id, purpose)
		if err != nil {
			return opened, err
		}
		if !needsRenewal(opened.Tokens, purpose) {
			return opened, nil
		}
		renewed, err := s.renew(ctx, id, opened.Account, purpose)
		switch {
		case !errors.Is(err, database.ErrBusy):
			return renewed, err
		case isValid(opened.Tokens):
			return opened, nil
		}
		// This request keeps no connection of the database while it waits.
		if err := wait.For(limit, backoff.Next()); err != nil {
			return Session{Account: opened.Account}, fmt.Errorf("%w: another request waits for it: %w", ErrProviderIsAway, err)
		}
	}
}

// isValid says that the access token does not end on its way to the settings API.
func isValid(tokens Tokens) bool { return tokens.lastsFor(renewBefore) }

// needsRenewal is also true for a use with a valid token that is not new: otherwise, the session of the provider could end
// while the person works. A token with an unknown end can have ended, so a question of the script renews it too.
// Without a refresh token, the access token works until its end.
func needsRenewal(tokens Tokens, purpose Purpose) bool {
	if !isValid(tokens) {
		return true
	}
	isOld := time.Since(tokens.Received) >= providerDelay
	return isOld && tokens.Refresh != "" && (purpose == Use || tokens.hasUnknownEnd())
}

// read gives the stored session. An action of the person with a valid token extends it at once.
// Without a valid token, only the renewal does this: a rejected action does not extend the session.
func (s *Sessions) read(ctx context.Context, id string, purpose Purpose) (Session, error) {
	var opened Session
	ended := ""
	err := s.store.UseSession(ctx, HashOf(id), func(found database.Session) (database.Change, error) {
		opened.Account = found.Account
		if found.Expired {
			ended = reasonTimeLimit
			return database.Change{Remove: true}, nil
		}
		tokens, err := s.unseal(found.ID, found.Tokens)
		if err != nil {
			ended = reasonUnreadable
			return database.Change{Remove: true}, nil //nolint:nilerr // The reason is in the log.
		}
		opened.Tokens = tokens
		return database.Change{Used: purpose == Use && isValid(tokens)}, nil
	})
	return s.answer(ctx, opened, ended, err)
}

// renew gets new tokens and stores them. It gives database.ErrBusy at once if this is not possible now.
func (s *Sessions) renew(ctx context.Context, id string, person account.Account, purpose Purpose) (Session, error) {
	// The provider, and then the time to store the tokens. It is less than the time limit of the database for a transaction.
	const renewTime = 9 * time.Second
	// A person can close the page while the provider gives new tokens. The old refresh token does not work after that,
	// so the new one must still be stored.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(platform.WithAccount(ctx, person.Subject)), renewTime)
	defer cancel()
	opened := Session{Account: person}
	ended := ""
	const reasonNoRefresh = "the access token has ended, and there is no refresh token"
	err := s.store.RenewSession(ctx, HashOf(id), func(found database.Session) (database.Change, error) {
		tokens, err := s.unseal(found.ID, found.Tokens)
		if err != nil {
			return database.Change{}, err
		}
		change := database.Change{Used: purpose == Use}
		// Another request can have done it since the first look.
		if needsRenewal(tokens, purpose) {
			if tokens.Refresh == "" {
				ended = reasonNoRefresh
				return database.Change{Remove: true}, nil
			}
			tokens, change.Tokens, err = s.askProvider(ctx, found, tokens)
		}
		if errors.Is(err, ErrRefused) {
			ended = ErrRefused.Error()
			return database.Change{Remove: true}, nil
		}
		opened.Tokens = tokens
		return change, err
	})
	return s.answer(ctx, opened, ended, err)
}

// answer gives the session only if it is open, and logs its end.
func (s *Sessions) answer(ctx context.Context, opened Session, ended string, err error) (Session, error) {
	switch {
	case errors.Is(err, database.ErrNotFound):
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
func (s *Sessions) AccountOf(ctx context.Context, id string) (account.Account, error) {
	if id == "" {
		return account.Account{}, ErrEnded
	}
	var person account.Account
	err := s.store.UseSession(ctx, HashOf(id), func(found database.Session) (database.Change, error) {
		if found.Expired {
			return database.Change{}, ErrEnded
		}
		person = found.Account
		return database.Change{}, nil
	})
	if errors.Is(err, database.ErrNotFound) {
		return account.Account{}, ErrEnded
	}
	return person, err
}

// Left gives the time until the end of an open session, or ErrEnded. With an error, it gives only the account, if known.
// The question does not extend the session.
func (s *Sessions) Left(ctx context.Context, id string) (account.Account, TimeLeft, error) {
	if id == "" {
		return account.Account{}, TimeLeft{}, ErrEnded
	}
	var person account.Account
	var left TimeLeft
	err := s.store.UseSession(ctx, HashOf(id), func(found database.Session) (database.Change, error) {
		person = found.Account
		if found.Expired {
			return database.Change{}, ErrEnded
		}
		tokens, err := s.unseal(found.ID, found.Tokens)
		if err != nil {
			// Nothing can use this session. The next request that opens it logs its end.
			return database.Change{}, fmt.Errorf("%w: %w", ErrEnded, err)
		}
		left = timeLeft(found.LeftWithoutActivity, found.LeftInTotal, tokens)
		return database.Change{}, nil
	})
	if errors.Is(err, database.ErrNotFound) {
		return account.Account{}, TimeLeft{}, ErrEnded
	}
	return person, left, err
}

// timeLeft counts from the limits of the stored session. The provider can end its own session one minute earlier.
func timeLeft(withoutActivity, inTotal time.Duration, tokens Tokens) TimeLeft {
	withoutActivity, limit := withoutActivity-providerDelay, inTotal-providerDelay
	if tokens.Refresh == "" && !tokens.hasUnknownEnd() {
		limit = min(limit, time.Until(tokens.Expires)-renewBefore)
	}
	return TimeLeft{Time: max(0, min(withoutActivity, limit)), CanExtend: limit > withoutActivity}
}

// askProvider gives the tokens to use, and their encrypted form if they are new.
func (s *Sessions) askProvider(ctx context.Context, found database.Session, old Tokens) (Tokens, []byte, error) {
	// More than one call of the identity provider.
	const providerTime = 8 * time.Second
	limited, cancel := context.WithTimeout(ctx, providerTime)
	defer cancel()
	renewed, err := s.provider.Refresh(limited, found.Account, old)
	switch {
	case errors.Is(err, ErrRefused):
		return Tokens{}, nil, err
	case err != nil && old.lastsFor(0):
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
	if id == "" {
		return Session{}, ErrEnded
	}
	found, err := s.store.RemoveSession(ctx, HashOf(id))
	if errors.Is(err, database.ErrNotFound) {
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

func (s *Sessions) logEnd(ctx context.Context, person account.Account, reason string) {
	s.logger.InfoContext(ctx, string(events.EventSessionEnded), slog.String("account", person.Subject), slog.String("reason", reason))
}

// seal binds the encrypted tokens to their row: in another row, unseal fails.
func (s *Sessions) seal(id database.Hash, tokens Tokens) ([]byte, error) {
	if err := tokens.check(); err != nil {
		return nil, err
	}
	plain, err := json.Marshal(tokens)
	if err != nil {
		return nil, fmt.Errorf("encode the tokens: %w", err)
	}
	return s.cipher.Seal(nil, nil, plain, id[:]), nil //nolint:gosec // This cipher makes a random nonce itself.
}

func (s *Sessions) unseal(id database.Hash, sealed []byte) (Tokens, error) {
	if err := assert.Parameter("sealed", len(sealed) > 0, "use the encrypted tokens"); err != nil {
		return Tokens{}, err
	}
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
