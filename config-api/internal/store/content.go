package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/domain"
)

// These types are the stored form. The published revisions have the same form.
type storedHop struct {
	Host string `json:"host"`
	Port uint16 `json:"port"`
}

type storedValues struct {
	NextHop   storedHop `json:"nextHop"`
	SpamLevel int       `json:"spamLevel"`
}

type storedDomain struct {
	Domain string `json:"domain"`
	storedValues
}

// Values are the settings of one domain.
type Values struct {
	NextHop   domain.NextHop
	SpamLevel domain.SpamLevel
}

func toStored(values Values) storedValues {
	return storedValues{storedHop{values.NextHop.Host(), values.NextHop.Port()}, values.SpamLevel.Int()}
}

// fromStored checks the values again. The list of own addresses can have changed since then, so it is not part of this check.
func fromStored(stored storedValues) (Values, error) {
	address := net.JoinHostPort(stored.NextHop.Host, strconv.Itoa(int(stored.NextHop.Port)))
	hop, hopErr := domain.ParseNextHop(address, domain.Gateway{})
	level, levelErr := domain.ParseSpamLevel(stored.SpamLevel)
	return Values{hop, level}, errors.Join(hopErr, levelErr)
}

func encodeValues(values Values) ([]byte, error) {
	return json.Marshal(toStored(values))
}

func decodeValues(content []byte) (Values, error) {
	var stored storedValues
	if err := json.Unmarshal(content, &stored); err != nil {
		return Values{}, fmt.Errorf("stored values: %w", err)
	}
	values, err := fromStored(stored)
	if err != nil {
		return Values{}, fmt.Errorf("stored values: %w", err)
	}
	return values, nil
}

func encodeSettings(settings domain.Settings) ([]byte, error) {
	stored := []storedDomain{}
	for _, item := range settings.Domains() {
		stored = append(stored, storedDomain{item.Name.String(), toStored(Values{item.NextHop, item.SpamLevel})})
	}
	return json.Marshal(stored)
}

func decodeSettings(content []byte) (domain.Settings, error) {
	var stored []storedDomain
	if err := json.Unmarshal(content, &stored); err != nil {
		return domain.Settings{}, fmt.Errorf("stored settings: %w", err)
	}
	domains := make([]domain.Domain, 0, len(stored))
	for _, item := range stored {
		name, nameErr := domain.ParseDomainName(item.Domain)
		values, valueErr := fromStored(item.storedValues)
		if err := errors.Join(nameErr, valueErr); err != nil {
			return domain.Settings{}, fmt.Errorf("stored settings of %q: %w", item.Domain, err)
		}
		domains = append(domains, domain.Domain{Name: name, NextHop: values.NextHop, SpamLevel: values.SpamLevel})
	}
	return domain.NewSettings(domains)
}
