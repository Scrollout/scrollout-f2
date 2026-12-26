package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/Scrollout/scrollout-f2/admin-ui/internal/apiclient"
	"github.com/Scrollout/scrollout-f2/admin-ui/internal/login"
	"github.com/Scrollout/scrollout-f2/admin-ui/internal/pages"
	"github.com/Scrollout/scrollout-f2/admin-ui/internal/platform"
	"github.com/Scrollout/scrollout-f2/admin-ui/internal/session"
	"github.com/Scrollout/scrollout-f2/admin-ui/internal/store"
)

const address = ":8080"

// serve answers the browser until the context ends.
func serve(ctx context.Context, config *platform.Config, logger *slog.Logger) error {
	settings := login.Settings{
		Issuer:   config.Required("F2_ISSUER"),
		ClientID: config.Required("F2_CLIENT_ID"),
		Scopes:   strings.Fields(config.Required("F2_SCOPES")),
		Address:  config.Required("F2_PUBLIC_ADDRESS"),
	}
	settingsAPI := config.Required("F2_SETTINGS_API")
	secretFile, keyFile := config.Required("F2_CLIENT_SECRET_FILE"), config.Required("F2_SESSION_KEY_FILE")
	if err := config.Err(); err != nil {
		return err
	}
	secret, err := os.ReadFile(secretFile) //nolint:gosec // The installation names the file.
	if err != nil {
		return fmt.Errorf("read the client secret: %w", err)
	}
	settings.ClientSecret = strings.TrimSpace(string(secret))
	key, err := readKey(keyFile)
	if err != nil {
		return err
	}
	data, err := store.Open(ctx, "")
	if err != nil {
		return err
	}
	defer data.Close()

	provider := login.NewProvider(settings)
	sessions, err := session.New(logger, data, provider, key)
	if err != nil {
		return err
	}
	handler, err := pages.New(pages.Parts{
		Logger: logger, Sessions: sessions, Login: login.New(logger, data, sessions, provider),
		API: apiclient.New(settingsAPI), Issuer: settings.Issuer,
	})
	if err != nil {
		return err
	}
	service := platform.NewService(logger, platform.HealthAddress)
	service.Serve(address, handler)
	return service.Run(ctx)
}

// readKey reads the key for the tokens in the database. An error never shows the content of the file.
func readKey(file string) ([]byte, error) {
	content, err := os.ReadFile(file) //nolint:gosec // The installation names the file.
	if err != nil {
		return nil, fmt.Errorf("read the session key: %w", err)
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(content)))
	if err != nil {
		return nil, errors.New("the session key is not in Base64")
	}
	return key, nil
}
