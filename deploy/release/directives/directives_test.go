package directives_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Khaymah/dhow/deploy/release/directives"
)

func TestParse(t *testing.T) {
	cases := []struct {
		name string
		text string
		want directives.Result
		bad  bool
	}{
		{"phase and floor", "-- dhow:phase contract\n-- dhow:floor 0.1.0\n-- +goose Up\nSELECT 1;\n", directives.Result{Phases: []string{"contract"}, Floors: []string{"0.1.0"}}, false},
		{"case and spacing", "--   DHOW:PHASE   Expand  \r\n-- +goose Up\n", directives.Result{Phases: []string{"expand"}}, false},
		{"after no transaction", "-- +goose NO TRANSACTION\n-- dhow:phase expand\n-- +goose Up\n", directives.Result{Phases: []string{"expand"}}, false},
		{"backfill is known", "-- dhow:phase expand\n-- dhow:backfill small\n-- +goose Up\n", directives.Result{Phases: []string{"expand"}}, false},
		{"body comments are not directives", "-- dhow:phase expand\n-- +goose Up\n-- dhow:phase contract\nSELECT 1;\n", directives.Result{Phases: []string{"expand"}}, false},
		{"trailing words", "-- dhow:floor 0.1.0 x\n-- +goose Up\n", directives.Result{}, true},
		{"unknown directive", "-- dhow:phases expand\n-- +goose Up\n", directives.Result{}, true},
		{"missing value", "-- dhow:phase\n-- +goose Up\n", directives.Result{}, true},
		{"two phases are kept", "-- dhow:phase expand\n-- dhow:phase contract\n-- +goose Up\n", directives.Result{Phases: []string{"expand", "contract"}}, false},
	}
	for _, c := range cases {
		got, err := directives.Parse(c.text)
		if c.bad {
			require.ErrorIs(t, err, directives.ErrDirective, c.name)
			continue
		}
		require.NoError(t, err, c.name)
		assert.Equal(t, c.want, got, c.name)
	}
}
