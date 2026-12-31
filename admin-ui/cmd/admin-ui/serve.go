package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/apiclient"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/database"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/session"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/pages"
	"github.com/Scrollout/scrollout-f2-shared/platform"
)

// uiSettings are all settings of the pages.
type uiSettings struct {
	provider                 login.Settings
	settingsAPI              string
	address, healthAddress   string
	certificateFile, keyFile string
	key                      []byte
}

func readSettings(config *platform.Config) (uiSettings, error) {
	found := uiSettings{
		provider: login.Settings{
			Issuer:   config.Required("F2_ISSUER"),
			ClientID: config.Required("F2_CLIENT_ID"),
			Scopes:   strings.Fields(config.Required("F2_SCOPES")),
			Address:  config.Required("F2_PUBLIC_ADDRESS"),
		},
		settingsAPI: config.Required("F2_SETTINGS_API"),
		address:     config.Port("F2_PAGES_PORT"), healthAddress: config.Port("F2_HEALTH_PORT"),
		certificateFile: config.Required("F2_CERTIFICATE_FILE"), keyFile: config.Required("F2_KEY_FILE"),
	}
	secretFile, keyFile := config.Required("F2_CLIENT_SECRET_FILE"), config.Required("F2_SESSION_KEY_FILE")
	if err := config.Err(); err != nil {
		return uiSettings{}, err
	}
	secret, err := os.ReadFile(secretFile) //nolint:gosec // The installation names the file.
	if err != nil {
		return uiSettings{}, fmt.Errorf("read the client secret: %w", err)
	}
	found.provider.ClientSecret = strings.TrimSpace(string(secret))
	found.key, err = readKey(keyFile)
	return found, err
}

// serve answers the browser until the context ends.
func serve(ctx context.Context, config *platform.Config, logger *slog.Logger) error {
	found, err := readSettings(config)
	if err != nil {
		return err
	}
	data, err := database.Open(ctx, "")
	if err != nil {
		return err
	}
	defer data.Close()
	handler, err := newPages(found, data, logger)
	if err != nil {
		return err
	}
	certificate, err := platform.LoadCertificate(logger, found.certificateFile, found.keyFile)
	if err != nil {
		return err
	}
	service, err := platform.NewService(logger, found.healthAddress)
	if err != nil {
		return err
	}
	if err := service.Serve(platform.Port{
		Address: found.address, Certificate: certificate, Sender: platform.ForwardedAddress, Handler: handler, Fail: handler.Fault,
	}); err != nil {
		return err
	}
	return service.Run(ctx)
}

func newPages(found uiSettings, data *database.Store, logger *slog.Logger) (*pages.Pages, error) {
	provider, err := login.NewProvider(found.provider)
	if err != nil {
		return nil, err
	}
	sessions, err := session.New(logger, data, provider, found.key)
	if err != nil {
		return nil, err
	}
	logins, err := login.New(logger, data, sessions, provider)
	if err != nil {
		return nil, err
	}
	client, err := apiclient.New(found.settingsAPI)
	if err != nil {
		return nil, fmt.Errorf("setting F2_SETTINGS_API: %w", err)
	}
	return pages.New(pages.Parts{Logger: logger, Sessions: sessions, Login: logins, API: client})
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
