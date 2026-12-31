package database_test

import (
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/database"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	opened := expect.Must(database.Open(t.Context(), "postgres://127.0.0.1:1/settings"))
	defer opened.Close()
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "Write", Parameter: "work", Call: func() error { return opened.Write(t.Context(), nil) }},
		{Function: "Read", Parameter: "work", Call: func() error { return opened.Read(t.Context(), nil) }},
		{Function: "Ask", Parameter: "question", Call: func() error { _, err := database.Ask[int](t.Context(), opened, nil); return err }},
		{Function: "Ask", Parameter: "d", Call: func() error { _, err := database.Ask[int](t.Context(), nil, nil); return err }},
	})
}
