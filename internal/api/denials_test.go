package api

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDenialWindowCarriesTheSuppressedCount(t *testing.T) { // spec: S278-24
	var d denials
	var recorded []int
	emit := func(n int) error { recorded = append(recorded, n); return nil }
	at := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	for i := range 4 {
		require.NoError(t, d.record(401, at.Add(time.Duration(i)*time.Second), emit))
	}
	require.NoError(t, d.record(403, at, emit)) // each status has its own window
	require.Equal(t, []int{0, 0}, recorded)

	later := at.Add(denialWindow)
	require.Error(t, d.record(401, later, func(int) error { return errors.New("down") }))
	require.NoError(t, d.record(401, later, emit), "a failed write keeps the count")
	require.Equal(t, []int{0, 0, 3}, recorded)
}
