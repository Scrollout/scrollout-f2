package login

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"golang.org/x/oauth2"

	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// Only a provider that refuses ends a session. One that has a fault can work later.
func TestAFaultOfTheProviderIsNoRefusal(t *testing.T) {
	t.Parallel()
	expect.Equal(t, "no answer", errors.Is(tokenFault(errors.New("away")), errAway), true)
	expect.Equal(t, "no response", errors.Is(tokenFault(&oauth2.RetrieveError{}), errAway), false)
	for status, want := range map[int]bool{400: false, 499: false, 500: true, 503: true} {
		fault := tokenFault(&oauth2.RetrieveError{Response: &http.Response{StatusCode: status}})
		expect.Equal(t, fmt.Sprintf("status %d means away", status), errors.Is(fault, errAway), want)
	}
}
