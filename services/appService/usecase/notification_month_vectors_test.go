package usecase

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"chjpcoj.com.innerlamp/services/appService/domain"
)

// TestMonthBucketVectors reads the product rule file from the repo, never a
// copy: every case is the month an instant falls in for the account zone.
func TestMonthBucketVectors(t *testing.T) {
	path := findNotificationRule(t, "month-bucket.json")
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	var vectors struct {
		Cases []struct {
			Name  string `json:"name"`
			Input struct {
				CreatedAt string `json:"created_at"`
				TimeZone  string `json:"time_zone"`
			} `json:"input"`
			Expected struct {
				Month string `json:"month"`
			} `json:"expected"`
		} `json:"cases"`
	}
	require.NoError(t, json.Unmarshal(raw, &vectors))
	require.Len(t, vectors.Cases, 10, "the product file has 10 cases; regenerate it via the BA, do not edit numbers")

	for _, c := range vectors.Cases {
		t.Run(c.Name, func(t *testing.T) {
			at, err := time.Parse(time.RFC3339, c.Input.CreatedAt)
			require.NoError(t, err)
			loc, err := time.LoadLocation(c.Input.TimeZone)
			require.NoError(t, err)
			assert.Equal(t, c.Expected.Month, monthOf(at, loc))
		})
	}
}

// TestMonthBucketDSTAndCursor — a DST transition must not move a month, and a
// cursor round-trips through the zone it was issued in.
func TestMonthBucketDSTAndCursor(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)
	// 2026-03-08 02:30 does not exist locally; the instant is 07:30Z, still March.
	at := time.Date(2026, 3, 8, 7, 30, 0, 0, time.UTC)
	assert.Equal(t, "2026-03", monthOf(at, ny))
	// 2026-11-01 01:30 happens twice; both instants are November.
	assert.Equal(t, "2026-11", monthOf(time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC), ny))
	assert.Equal(t, "2026-11", monthOf(time.Date(2026, 11, 1, 6, 30, 0, 0, time.UTC), ny))

	c := domain.NotificationCursor{Month: "2026-03", CreatedAt: &at, ID: 7}
	got, err := decodeCursor(encodeCursor(c), ny)
	require.NoError(t, err)
	assert.Equal(t, "2026-03", got.Month)
	require.NotNil(t, got.CreatedAt)
	assert.True(t, got.CreatedAt.Equal(at))
	assert.Equal(t, int64(7), got.ID)
}

func findNotificationRule(t *testing.T, name string) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		p := filepath.Join(dir, "docs", "product", "notification", "rules", name)
		if _, err := os.Stat(p); err == nil {
			return p
		}
		parent := filepath.Dir(dir)
		require.NotEqual(t, dir, parent, "rule file %q not found above the package", name)
		dir = parent
	}
}
