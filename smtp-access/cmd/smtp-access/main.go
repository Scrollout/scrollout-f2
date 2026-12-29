// Command smtp-access answers Postfix and Rspamd from the settings copy of this mail server.
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/Scrollout/scrollout-f2/smtp-access/internal/messagesettings"
	"github.com/Scrollout/scrollout-f2/smtp-access/internal/platform"
	"github.com/Scrollout/scrollout-f2/smtp-access/internal/policy"
	"github.com/Scrollout/scrollout-f2/smtp-access/internal/revisions"
	"github.com/Scrollout/scrollout-f2/smtp-access/internal/socketmap"
	"github.com/Scrollout/scrollout-f2/smtp-access/internal/tcp"
)

const (
	policyAddress          = ":10031"
	socketmapAddress       = ":10032"
	messageSettingsAddress = ":8080"
	stateAddress           = ":8081"
)

func main() {
	config := platform.NewConfig(os.LookupEnv)
	logger := platform.NewLogger(os.Stdout, "smtp-access", config.LogLevel())
	if err := run(config, logger); err != nil {
		logger.Error("the service ends with an error", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(config *platform.Config, logger *slog.Logger) error {
	source, folderName := config.Required("F2_SETTINGS_SOURCE"), config.Required("F2_SETTINGS_FOLDER")
	if err := config.Err(); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	folder, err := revisions.OpenFolder(folderName)
	if err != nil {
		return err
	}
	settings, err := revisions.Open(logger, folder, revisions.NewClient(source))
	if err != nil {
		return errors.Join(err, folder.Close())
	}
	recipients, err := tcp.Listen(ctx, logger, policyAddress, policy.New(logger, settings).Answer)
	if err != nil {
		return errors.Join(err, folder.Close())
	}
	lookups, err := tcp.Listen(ctx, logger, socketmapAddress, socketmap.New(settings.Current).Answer)
	if err != nil {
		return errors.Join(err, folder.Close())
	}
	service := platform.NewService(logger, platform.HealthAddress)
	service.Serve(messageSettingsAddress, messagesettings.Handler(logger, settings.Get))
	service.Serve(stateAddress, settings.Handler(logger))
	service.Go(recipients.Run)
	service.Go(lookups.Run)
	service.Go(settings.Run)
	return errors.Join(service.Run(ctx), folder.Close())
}
