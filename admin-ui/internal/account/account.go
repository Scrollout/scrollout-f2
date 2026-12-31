// Package account names the person who uses the admin UI.
package account

import (
	"errors"

	"github.com/Scrollout/scrollout-f2-shared/assert"
)

// Account is a person. Issuer and subject identify the person, the name is only for display.
type Account struct {
	Issuer  string
	Subject string
	Name    string
}

// Check accepts only a complete account.
func (a Account) Check() error {
	return errors.Join(
		assert.Text("Account.Issuer", a.Issuer), assert.Text("Account.Subject", a.Subject), assert.Text("Account.Name", a.Name))
}
