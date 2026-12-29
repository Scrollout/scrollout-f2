package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"

	"github.com/Scrollout/scrollout-f2/config-api/internal/api"
	"github.com/Scrollout/scrollout-f2/config-api/internal/apply"
	"github.com/Scrollout/scrollout-f2/config-api/internal/domain"
	"github.com/Scrollout/scrollout-f2/config-api/internal/platform"
	"github.com/Scrollout/scrollout-f2/config-api/internal/store"
)

const (
	settingsAddress  = ":8080"
	publishedAddress = ":8081"
	statePort        = "8081"
)

// serve runs one of the process types read, write and worker.
func serve(ctx context.Context, process string, config *platform.Config, logger *slog.Logger) error {
	settings, err := store.Open(ctx, "")
	if err != nil {
		return err
	}
	defer settings.Close()
	service := platform.NewService(logger, platform.HealthAddress)

	if process == "worker" {
		namespace, set := config.Required("F2_NAMESPACE"), config.Required("F2_MAIL_SERVERS")
		if err = config.Err(); err != nil {
			return err
		}
		pods, podsErr := apply.NewPods(namespace, set, statePort)
		if podsErr != nil {
			return podsErr
		}
		service.Go(apply.NewWorker(logger, settings, apply.NewClient(pods)).Run)
		return service.Run(ctx)
	}

	tokens := api.NewTokens(api.TokenRules{
		Issuer:    config.Required("F2_ISSUER"),
		Audience:  config.Required("F2_AUDIENCE"),
		RoleClaim: config.Required("F2_ROLE_CLAIM"),
		Role:      config.Required("F2_ADMINISTRATOR_ROLE"),
	})
	var gateway domain.Gateway
	if process == "write" {
		if gateway, err = readGateway(config); err != nil {
			return err
		}
	}
	if err = config.Err(); err != nil {
		return err
	}
	service.Go(func(ctx context.Context) error { return tokens.Load(ctx, logger) })
	handlers := api.New(logger, settings, tokens, gateway)
	if process == "write" {
		service.Serve(settingsAddress, handlers.Write())
		return service.Run(ctx)
	}
	service.Serve(settingsAddress, handlers.Read())
	service.Serve(publishedAddress, handlers.Published())
	return service.Run(ctx)
}

// readGateway reads the names, addresses and networks that no next hop may have. Each one is a list with commas.
func readGateway(config *platform.Config) (domain.Gateway, error) {
	var gateway domain.Gateway
	for name := range strings.SplitSeq(config.Required("F2_GATEWAY_NAMES"), ",") {
		gateway.Names = append(gateway.Names, strings.ToLower(strings.TrimSuffix(name, ".")))
	}
	var faults error
	for text := range strings.SplitSeq(config.Required("F2_GATEWAY_ADDRESSES"), ",") {
		address, err := netip.ParseAddr(text)
		if err != nil {
			faults = errors.Join(faults, fmt.Errorf("setting F2_GATEWAY_ADDRESSES: %w", err))
		}
		gateway.Addresses = append(gateway.Addresses, address)
	}
	for text := range strings.SplitSeq(config.Required("F2_CLUSTER_NETWORKS"), ",") {
		network, err := netip.ParsePrefix(text)
		if err != nil {
			faults = errors.Join(faults, fmt.Errorf("setting F2_CLUSTER_NETWORKS: %w", err))
		}
		gateway.Networks = append(gateway.Networks, network)
	}
	return gateway, faults
}
