// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.

package dump_test

import (
	"encoding/json"
	"testing"

	"sukramj.dev/go-hamqtt/internal/dump"
)

// TestIsMigrationRequestFollowsCore: Home Assistant pops `migr_discvry`,
// takes it as `migrate_discovery` when it is truthy, and accepts the rest
// only as exactly `{"migrate_discovery": true}`; anything else is read as a
// config. Each case is one branch of that.
func TestIsMigrationRequestFollowsCore(t *testing.T) {
	t.Parallel()

	cases := map[string]bool{
		`{"migrate_discovery":true}`:                      true,
		`{"migr_discvry":true}`:                           true,
		`{"migr_discvry":true,"migrate_discovery":false}`: true,
		`{"migr_discvry":false,"migrate_discovery":true}`: true,
		`{"migr_discvry":true,"migrate_discovery":true}`:  true,
		`{"migrate_discovery":false}`:                     false,
		`{"migr_discvry":false}`:                          false,
		`{"migrate_discovery":true,"name":"x"}`:           false,
		`{"migr_discvry":true,"name":"x"}`:                false,
		`{"migrate_discovery":"yes"}`:                     false,
		`{"name":"x","unique_id":"u","state_topic":"s"}`:  false,
	}
	for raw, want := range cases {
		var body map[string]any
		if err := json.Unmarshal([]byte(raw), &body); err != nil {
			t.Fatal(err)
		}
		if got := dump.IsMigrationRequest(body); got != want {
			t.Errorf("%s: IsMigrationRequest = %v, want %v", raw, got, want)
		}
	}
}
