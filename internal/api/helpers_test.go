package api_test

import (
	"testing"

	"fotografia/internal/api/apitest"
)

func countShares(t *testing.T, app *apitest.App) int {
	t.Helper()
	return apitest.CountRows(t, app, `SELECT COUNT(*) FROM shares`)
}
